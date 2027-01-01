package llms

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/jsonschema"
)

func textPart(content string) spec.Part {
	return spec.Part{Type: spec.TextMessage, Content: content}
}

func TestAnthropicMessagesToInputKeepsInstructionRoles(t *testing.T) {
	msgs, err := (Anthropic{}).messagesToInput([]spec.Message{
		{Role: spec.RoleSystem, Parts: []spec.Part{textPart("follow policy")}},
		{Role: spec.RoleDeveloper, Parts: []spec.Part{textPart("summarize the conversation")}},
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("convert messages: %v", err)
	}
	if len(msgs) != 3 || msgs[0]["role"] != spec.RoleSystem || msgs[1]["role"] != spec.RoleSystem || msgs[2]["role"] != spec.RoleUser {
		t.Fatalf("unexpected conversation messages: %#v", msgs)
	}
	if msgs[0]["content"].([]map[string]any)[0]["text"] != "follow policy" || msgs[1]["content"].([]map[string]any)[0]["text"] != "summarize the conversation" {
		t.Fatalf("instruction text was not kept: %#v", msgs)
	}
}

func TestAnthropicMessagesToInputKeepsMidConversationSystem(t *testing.T) {
	msgs, err := (Anthropic{}).messagesToInput([]spec.Message{
		{Role: spec.RoleSystem, Parts: []spec.Part{textPart("follow policy")}},
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
		{Role: spec.RoleDeveloper, Parts: []spec.Part{{Type: spec.TextMessage, Content: "task succeeded", Cache: true}}},
		{Role: spec.RoleSystem},
	})
	if err != nil {
		t.Fatalf("convert messages: %v", err)
	}
	if len(msgs) != 3 || msgs[0]["role"] != spec.RoleSystem || msgs[1]["role"] != spec.RoleUser || msgs[2]["role"] != spec.RoleSystem {
		t.Fatalf("instruction roles should stay in messages: %#v", msgs)
	}
	blocks := msgs[2]["content"].([]map[string]any)
	if len(blocks) != 1 || blocks[0]["text"] != "task succeeded" || blocks[0]["cache_control"] == nil {
		t.Fatalf("unexpected mid-conversation system content: %#v", blocks)
	}
}

func TestAnthropicMessagesToInputConvertsToolResultTurn(t *testing.T) {
	msgs, err := (Anthropic{}).messagesToInput([]spec.Message{{
		Role: spec.RoleTool,
		Parts: []spec.Part{{
			Type:    spec.TextMessage,
			Content: "sunny",
			ToolCall: spec.ToolCall{
				Id:        "tool-1",
				Name:      "weather",
				Arguments: `{"city":"Shanghai"}`,
			},
		}},
	}})
	if err != nil {
		t.Fatalf("convert messages: %v", err)
	}
	if len(msgs) != 1 {
		t.Fatalf("unexpected message count: %d", len(msgs))
	}
	if got := msgs[0]["role"]; got != spec.RoleUser {
		t.Fatalf("unexpected tool-result role: %v", got)
	}
	toolResult := msgs[0]["content"].([]map[string]any)[0]
	if got := toolResult["type"]; got != "tool_result" {
		t.Fatalf("unexpected tool-result type: %v", got)
	}
	if got := toolResult["tool_use_id"]; got != "tool-1" {
		t.Fatalf("unexpected tool-use id: %v", got)
	}
	if got := toolResult["content"]; got != "sunny" {
		t.Fatalf("unexpected tool-result content: %v", got)
	}
}

func TestAnthropicMessagesToInputPacksOneToolTurn(t *testing.T) {
	msgs, err := (Anthropic{}).messagesToInput([]spec.Message{{
		Role: spec.RoleTool,
		Parts: []spec.Part{
			{Type: spec.TextMessage, Content: "sunny", ToolCall: spec.ToolCall{Id: "tool-1"}},
			{Type: spec.TextMessage, Content: "clear", ToolCall: spec.ToolCall{Id: "tool-1"}},
			{Type: spec.TextMessage, Content: "12", ToolCall: spec.ToolCall{Id: "tool-2"}},
		},
	}})
	if err != nil {
		t.Fatalf("convert messages: %v", err)
	}
	if len(msgs) != 1 || msgs[0]["role"] != spec.RoleUser {
		t.Fatalf("unexpected tool turn: %#v", msgs)
	}
	blocks := msgs[0]["content"].([]map[string]any)
	if len(blocks) != 2 || blocks[0]["tool_use_id"] != "tool-1" || blocks[1]["tool_use_id"] != "tool-2" {
		t.Fatalf("unexpected tool results: %#v", blocks)
	}
	if blocks[1]["content"] != "12" {
		t.Fatalf("second result was not kept separate: %#v", blocks[1])
	}
}

func TestAnthropicMessagesToInputKeepsURLSources(t *testing.T) {
	for _, tt := range []struct {
		name        string
		messageType string
		contentType string
	}{
		{name: "image", messageType: spec.ImageMessage, contentType: "image"},
		{name: "file", messageType: spec.FileMessage, contentType: "document"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			msgs, err := (Anthropic{}).messagesToInput([]spec.Message{{
				Role: spec.RoleUser,
				Parts: []spec.Part{{
					Type:    tt.messageType,
					Content: "https://example.com/content",
				}},
			}})
			if err != nil {
				t.Fatalf("convert messages: %v", err)
			}
			if len(msgs) != 1 {
				t.Fatalf("unexpected message count: %d", len(msgs))
			}
			content := msgs[0]["content"].([]map[string]any)[0]
			if content["type"] != tt.contentType {
				t.Fatalf("unexpected content type: %v", content["type"])
			}
			source := content["source"].(map[string]any)
			if source["type"] != "url" || source["url"] != "https://example.com/content" {
				t.Fatalf("unexpected source: %#v", source)
			}
		})
	}
}

func TestAnthropicBuildBodyKeepsConfiguredSystem(t *testing.T) {
	body, err := (Anthropic{system: "configured instruction"}).buildBody([]spec.Message{
		{Role: spec.RoleDeveloper, Parts: []spec.Part{textPart("request instruction")}},
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("build body: %v", err)
	}
	systemMsgs := body["system"].([]map[string]any)
	if len(systemMsgs) != 1 || systemMsgs[0]["text"] != "configured instruction" {
		t.Fatalf("configured system was merged with messages: %#v", systemMsgs)
	}
	msgs := body["messages"].([]map[string]any)
	if len(msgs) != 2 || msgs[0]["role"] != spec.RoleSystem || msgs[0]["content"].([]map[string]any)[0]["text"] != "request instruction" {
		t.Fatalf("request instruction should stay in messages: %#v", msgs)
	}
}

func TestAnthropicBuildBodySetsOutputFormat(t *testing.T) {
	format := jsonschema.Value{"type": "json_schema", "schema": map[string]any{"type": "object"}}
	body, err := (Anthropic{format: format}).buildBody([]spec.Message{
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("build body: %v", err)
	}
	outputConfig, ok := body["output_config"].(map[string]any)
	if !ok || outputConfig["format"] == nil {
		t.Fatalf("missing output format: %#v", body["output_config"])
	}
	got, ok := outputConfig["format"].(jsonschema.Value)
	if !ok || got["type"] != "json_schema" {
		t.Fatalf("unexpected format: %#v", outputConfig["format"])
	}
	plain, err := (Anthropic{}).buildBody([]spec.Message{
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("build plain body: %v", err)
	}
	if _, exists := plain["output_config"]; exists {
		t.Fatalf("format sent without a schema: %#v", plain["output_config"])
	}
}

func TestAnthropicBuildBodySetsThinking(t *testing.T) {
	format := jsonschema.Value{"type": "json_schema", "schema": map[string]any{"type": "object"}}
	body, err := (Anthropic{format: format, thinking: "high"}).buildBody([]spec.Message{
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("build body: %v", err)
	}
	outputConfig, _ := body["output_config"].(map[string]any)
	if outputConfig["effort"] != "high" || outputConfig["format"] == nil {
		t.Fatalf("thinking was not merged: %#v", outputConfig)
	}
	only, err := (Anthropic{thinking: "low"}).buildBody([]spec.Message{
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("build thinking body: %v", err)
	}
	outputConfig, _ = only["output_config"].(map[string]any)
	if outputConfig["effort"] != "low" || outputConfig["format"] != nil {
		t.Fatalf("thinking-only config: %#v", outputConfig)
	}
}

func TestAnthropicBuildBodyAllowsAssistantFinalTurn(t *testing.T) {
	_, err := (Anthropic{}).buildBody([]spec.Message{
		{Role: spec.RoleSystem, Parts: []spec.Part{textPart("follow policy")}},
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
	})
	if err != nil {
		t.Fatalf("system instruction followed by user should be valid: %v", err)
	}

	_, err = (Anthropic{}).buildBody([]spec.Message{{
		Role:  spec.RoleDeveloper,
		Parts: []spec.Part{textPart("summarize")},
	}})
	if err != nil {
		t.Fatalf("system message without a user turn should be valid: %v", err)
	}

	body, err := (Anthropic{}).buildBody([]spec.Message{{
		Role:  spec.RoleAssistant,
		Parts: []spec.Part{textPart("prefill")},
	}})
	if err != nil {
		t.Fatalf("assistant final turn: %v", err)
	}
	prefill := body["messages"].([]map[string]any)
	prefillContent := prefill[0]["content"].([]map[string]any)
	if len(prefill) != 1 || prefill[0]["role"] != spec.RoleAssistant || prefillContent[0]["text"] != "prefill" {
		t.Fatalf("assistant prefill was dropped: %#v", prefill)
	}

	_, err = (Anthropic{}).buildBody([]spec.Message{
		{Role: spec.RoleUser, Parts: []spec.Part{textPart("hello")}},
		{Role: spec.RoleSystem, Parts: []spec.Part{textPart("task succeeded")}},
	})
	if err != nil {
		t.Fatalf("conversation ending on system should be valid: %v", err)
	}
}

func TestAnthropicParseResKeepsOneTurnInPartOrder(t *testing.T) {
	message, _, _ := (Anthropic{}).parseRes(map[string]any{
		"id": "msg-1",
		"content": []any{
			map[string]any{"type": "text", "text": "checking"},
			map[string]any{"type": "tool_use", "id": "tool-1", "name": "first", "input": map[string]any{}},
			map[string]any{"type": "tool_use", "id": "tool-2", "name": "second", "input": map[string]any{}},
		},
	})
	if message.Id != "msg-1" || message.Role != spec.RoleAssistant || len(message.Parts) != 3 {
		t.Fatalf("unexpected message: %#v", message)
	}
	if message.Parts[0].Type != spec.TextMessage || message.Parts[0].Content != "checking" {
		t.Fatalf("unexpected text part: %#v", message.Parts[0])
	}
	if message.Parts[1].Type != spec.ToolCallMessage || message.Parts[1].ToolCall.Id != "tool-1" || message.Parts[1].ToolCall.Name != "first" {
		t.Fatalf("unexpected first tool part: %#v", message.Parts[1])
	}
	if message.Parts[2].Type != spec.ToolCallMessage || message.Parts[2].ToolCall.Id != "tool-2" || message.Parts[2].ToolCall.Name != "second" {
		t.Fatalf("unexpected second tool part: %#v", message.Parts[2])
	}
}

func TestAnthropicToolsReturnsCopy(t *testing.T) {
	llm := Anthropic{tools: []spec.ToolDef{{Name: "search"}}}
	got := llm.Tools()
	if len(got) != 1 || got[0].Name != "search" {
		t.Fatalf("unexpected tools: %#v", got)
	}
	got[0].Name = "changed"
	got = append(got, spec.ToolDef{Name: "extra"})
	if len(llm.tools) != 1 || llm.tools[0].Name != "search" {
		t.Fatalf("Tools changed the model tools: %#v", llm.tools)
	}
	if (Anthropic{}).Tools() != nil {
		t.Fatal("empty model should return nil tools")
	}
}

func TestAnthropicToolUseInputIsJSONObject(t *testing.T) {
	messages := []spec.Message{{Role: spec.RoleAssistant, Parts: []spec.Part{{
		Type:     spec.ToolCallMessage,
		ToolCall: spec.ToolCall{Id: "tool-1", Name: "search", Arguments: `{"query":"go"}`},
	}}}}
	msgs, err := (Anthropic{}).messagesToInput(messages)
	if err != nil {
		t.Fatalf("convert tool call: %v", err)
	}
	input := msgs[0]["content"].([]map[string]any)[0]["input"].(map[string]any)
	if input["query"] != "go" {
		t.Fatalf("unexpected tool input: %#v", input)
	}
	messages[0].Parts[0].ToolCall.Arguments = `[]`
	if _, err := (Anthropic{}).messagesToInput(messages); err == nil {
		t.Fatal("non-object tool input should fail")
	}
}

func TestAnthropicThinkingAndRefusalClass(t *testing.T) {
	llm := Anthropic{}
	part := spec.Part{Type: spec.TextMessage, Class: spec.ClassReasoning, Content: "thinking", Signature: "sig-1"}
	block, err := llm.contentBlock(part)
	if err != nil {
		t.Fatalf("serialize thinking: %v", err)
	}
	if block["type"] != "thinking" || block["thinking"] != "thinking" || block["signature"] != "sig-1" {
		t.Fatalf("unexpected thinking block: %#v", block)
	}
	parsed := (Anthropic{}).partFromBlock(block)
	if parsed.Class != spec.ClassReasoning || parsed.Signature != "sig-1" || parsed.Content != "thinking" {
		t.Fatalf("thinking metadata was lost: %#v", parsed)
	}
	message, _, _ := llm.parseRes(map[string]any{
		"stop_reason": "refusal",
		"content":     []any{map[string]any{"type": "text", "text": "cannot help"}},
	})
	if len(message.Parts) != 1 || message.Parts[0].Class != spec.ClassRefusal {
		t.Fatalf("refusal channel was lost: %#v", message.Parts)
	}
	message, _, _ = llm.parseRes(map[string]any{
		"stop_reason": "refusal",
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "reason", "signature": "sig-1"},
			map[string]any{"type": "text", "text": "no"},
		},
	})
	if len(message.Parts) != 2 || message.Parts[0].Class != spec.ClassReasoning || message.Parts[0].Content != "reason" || message.Parts[0].Signature != "sig-1" || message.Parts[1].Class != spec.ClassRefusal || message.Parts[1].Content != "no" {
		t.Fatalf("refusal overwrote thinking: %#v", message.Parts)
	}
	replay, err := llm.contentBlock(message.Parts[0])
	if err != nil {
		t.Fatalf("replay thinking: %v", err)
	}
	if replay["type"] != "thinking" || replay["thinking"] != "reason" || replay["signature"] != "sig-1" {
		t.Fatalf("thinking replay: %#v", replay)
	}
}

func TestAnthropicCallUsesHeadersAndReturnsStreamErrors(t *testing.T) {
	t.Run("headers", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("anthropic-beta") != "one,two" {
				t.Errorf("unexpected headers: %#v", r.Header)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			if _, ok := body["anthropic_version"]; ok {
				t.Errorf("version must not be in the body: %#v", body)
			}
			if _, ok := body["anthropic_beta"]; ok {
				t.Errorf("beta flags must not be in the body: %#v", body)
			}
			_, _ = io.WriteString(w, `{"id":"msg-1","role":"assistant","content":[{"type":"text","text":"ok"}]}`)
		}))
		defer server.Close()
		llm := Anthropic{Addr: server.URL, Version: "2023-06-01", BetaFlags: []string{"one", "two"}}
		_, _, _, err := llm.Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
		if err != nil {
			t.Fatalf("call Anthropic: %v", err)
		}
	})

	t.Run("stream error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, `data: {"type":"error","error":{"message":"failed"}}`+"\n")
		}))
		defer server.Close()
		_, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
		if err == nil {
			t.Fatal("stream error event should return an error")
		}
	})
}

func TestAnthropicStreamPreservesThinkingAndEmitsRefusalClass(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg-1","role":"assistant","usage":{"input_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"reason"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-1"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"no"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"refusal"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, "data: "+event+"\n")
		}
	}))
	defer server.Close()
	emitter := &messageEmitter{}
	message, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, emitter)
	if err != nil {
		t.Fatalf("stream Anthropic: %v", err)
	}
	if len(message.Parts) != 2 || message.Parts[0].Class != spec.ClassReasoning || message.Parts[0].Content != "reason" || message.Parts[0].Signature != "sig-1" || message.Parts[1].Class != spec.ClassRefusal || message.Parts[1].Content != "no" {
		t.Fatalf("stream metadata was not preserved: %#v", message.Parts)
	}
	emittedRefusal := false
	for _, update := range emitter.updates {
		if update.index == 1 && update.part.Class == spec.ClassRefusal {
			emittedRefusal = true
		}
	}
	if !emittedRefusal {
		t.Fatal("refusal channel update was not emitted")
	}
}

func TestAnthropicStreamRejectsPrematureEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"message_start","message":{"id":"msg-2","role":"assistant"}}`+"\n")
	}))
	defer server.Close()

	_, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
	if err == nil {
		t.Fatal("stream without message_stop should fail")
	}
}

func TestAnthropicStreamAppliesStopReasonToFinalPartStatus(t *testing.T) {
	for _, test := range []struct {
		stopReason string
		status     int
	}{
		{stopReason: "end_turn", status: spec.StatusCompleted},
		{stopReason: "max_tokens", status: spec.StatusIncomplete},
	} {
		t.Run(test.stopReason, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, event := range []string{
					`{"type":"message_start","message":{"id":"msg-3","role":"assistant"}}`,
					`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
					`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"part"}}`,
					`{"type":"content_block_stop","index":0}`,
					`{"type":"message_delta","delta":{"stop_reason":"` + test.stopReason + `"},"usage":{"output_tokens":2}}`,
					`{"type":"message_stop"}`,
				} {
					_, _ = io.WriteString(w, "data: "+event+"\n")
				}
			}))
			defer server.Close()

			message, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
			if err != nil {
				t.Fatalf("stream Anthropic: %v", err)
			}
			if len(message.Parts) != 1 || message.Parts[0].Status != test.status {
				t.Fatalf("stop reason produced wrong final status: %#v", message.Parts)
			}
		})
	}
}

func TestAnthropicCallRejectsHTTPErrorForEventStream(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `data: {"type":"error","error":{"message":"rate limited"}}`+"\n")
	}))
	defer server.Close()

	_, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
	if err == nil {
		t.Fatal("non-2xx event stream response should fail")
	}
}

func TestAnthropicStreamIgnoresDeltaBeforeStart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg-early","role":"assistant"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"early"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, "data: "+event+"\n")
		}
	}))
	defer server.Close()
	message, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
	if err != nil {
		t.Fatalf("early delta: %v", err)
	}
	if len(message.Parts) != 0 {
		t.Fatalf("early delta created a part: %#v", message.Parts)
	}
}

func TestAnthropicStreamMessageDeltaWithoutUsage(t *testing.T) {
	for _, usage := range []string{"", `,"usage":null`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, event := range []string{
				`{"type":"message_start","message":{"id":"msg-usage","role":"assistant"}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"kept"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"message_delta","delta":{"stop_reason":"end_turn"}` + usage + `}`,
				`{"type":"message_stop"}`,
			} {
				_, _ = io.WriteString(w, "data: "+event+"\n")
			}
		}))
		message, usageOut, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
		server.Close()
		if err != nil {
			t.Fatalf("usage %q: %v", usage, err)
		}
		if len(message.Parts) != 1 || message.Parts[0].Content != "kept" || message.Parts[0].Status != spec.StatusCompleted || usageOut.OutputTokens != 0 {
			t.Fatalf("usage %q dropped the text: %#v usage=%#v", usage, message.Parts, usageOut)
		}
	}
}

func TestAnthropicStreamEmptyToolUseIsEmptyObject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, event := range []string{
			`{"type":"message_start","message":{"id":"msg-tool","role":"assistant"}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"ping","input":{}}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_2","name":"lookup","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"q\":"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"go\"}"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`{"type":"message_stop"}`,
		} {
			_, _ = io.WriteString(w, "data: "+event+"\n")
		}
	}))
	defer server.Close()
	message, _, _, err := (Anthropic{Addr: server.URL}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{textPart("hi")}}}, nil)
	if err != nil {
		t.Fatalf("stream tool use: %v", err)
	}
	if len(message.Parts) != 2 || message.Parts[0].ToolCall.Arguments != "{}" || message.Parts[1].ToolCall.Arguments != `{"q":"go"}` {
		t.Fatalf("tool arguments: %#v", message.Parts)
	}
	if _, err := (Anthropic{}).messagesToInput([]spec.Message{message}); err != nil {
		t.Fatalf("empty tool arguments were not an object: %v", err)
	}
}

func TestAnthropicRedactedThinkingRoundTrip(t *testing.T) {
	llm := Anthropic{}
	message, _, _ := llm.parseRes(map[string]any{
		"id":   "msg",
		"role": "assistant",
		"content": []any{map[string]any{
			"type": "redacted_thinking",
			"data": "secret",
		}},
	})
	msgs, err := llm.messagesToInput([]spec.Message{message})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := msgs[0]["content"].([]map[string]any)
	if len(content) != 1 || content[0]["type"] != "redacted_thinking" || content[0]["data"] != "secret" {
		t.Fatalf("redacted thinking: %#v", msgs)
	}
}
