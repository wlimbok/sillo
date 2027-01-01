package llms

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/objects"
)

type emittedMessagePart struct {
	id    string
	role  string
	index int
	part  spec.Part
}

type messageEmitter struct {
	updates []emittedMessagePart
}

func (e *messageEmitter) EmitMessagePart(id, role string, index int, part spec.Part) {
	e.updates = append(e.updates, emittedMessagePart{id: id, role: role, index: index, part: part})
}

func (*messageEmitter) EmitEvent(string, map[string]*objects.Value) {}

func TestResponseCallStreamsDistinctContentIndexes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.added\",\"item_id\":\"msg-1\",\"content_index\":0}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg-1\",\"content_index\":0,\"delta\":\"hello\"}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.done\",\"item_id\":\"msg-1\",\"content_index\":0,\"part\":{\"text\":\"hello\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.added\",\"item_id\":\"msg-1\",\"content_index\":1}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg-1\",\"content_index\":1,\"delta\":\"world\"}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.done\",\"item_id\":\"msg-1\",\"content_index\":1,\"part\":{\"text\":\"world\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n")
	}))
	defer server.Close()

	emitter := &messageEmitter{}
	_, _, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		emitter,
	)
	if err != nil {
		t.Fatalf("stream response: %v", err)
	}

	var completed []emittedMessagePart
	for _, update := range emitter.updates {
		if update.part.Status == spec.StatusCompleted {
			completed = append(completed, update)
		}
	}
	if len(completed) != 2 {
		t.Fatalf("unexpected completed parts: %#v", completed)
	}
	if completed[0].index != 0 || completed[0].part.Content != "hello" || completed[1].index != 1 || completed[1].part.Content != "world" {
		t.Fatalf("content indexes were collapsed: %#v", completed)
	}
}

func TestResponseStreamUsesOneTurnMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-1\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.added\",\"item_id\":\"msg-1\",\"content_index\":0,\"part\":{\"type\":\"output_text\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg-1\",\"content_index\":0,\"delta\":\"hi\"}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.done\",\"item_id\":\"msg-1\",\"content_index\":0,\"part\":{\"type\":\"output_text\",\"text\":\"hi\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_item.added\",\"item\":{\"id\":\"fc-1\",\"type\":\"function_call\",\"status\":\"in_progress\",\"name\":\"search\",\"arguments\":\"\",\"call_id\":\"call-1\"}}\n")
		_, _ = io.WriteString(w, `data: {"type":"response.function_call_arguments.delta","item_id":"fc-1","delta":"{\"q\":"}`+"\n")
		_, _ = io.WriteString(w, `data: {"type":"response.function_call_arguments.delta","item_id":"fc-1","delta":"\"x\"}"}`+"\n")
		_, _ = io.WriteString(w, `data: {"type":"response.output_item.done","item":{"id":"fc-1","type":"function_call","status":"completed","name":"search","arguments":"{\"q\":\"x\"}","call_id":"call-1"}}`+"\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-1\",\"output\":[],\"usage\":{\"input_tokens\":3,\"output_tokens\":4}}}\n")
	}))
	defer server.Close()

	emitter := &messageEmitter{}
	message, usage, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		emitter,
	)
	if err != nil {
		t.Fatalf("stream response: %v", err)
	}
	for _, update := range emitter.updates {
		if update.id != "msg-1" || update.role != spec.RoleAssistant {
			t.Fatalf("event was not this turn: %#v", update)
		}
	}
	var completed []emittedMessagePart
	for _, update := range emitter.updates {
		if update.part.Status == spec.StatusCompleted {
			completed = append(completed, update)
		}
	}
	if len(completed) != 2 || completed[0].index != 0 || completed[0].part.Content != "hi" || completed[0].part.Type != spec.TextMessage {
		t.Fatalf("unexpected text event: %#v", completed)
	}
	call := completed[1]
	if call.index != 1 || call.part.Type != spec.ToolCallMessage || call.part.ToolCall.Id != "call-1" || call.part.ToolCall.Name != "search" || call.part.ToolCall.Arguments != `{"q":"x"}` || call.part.ToolCall.CurArgPatch != "" {
		t.Fatalf("function call was not the next part: %#v", call)
	}
	if message.Id != "msg-1" || message.Role != spec.RoleAssistant || len(message.Parts) != 2 || message.Parts[0].Content != "hi" || message.Parts[1].ToolCall.Arguments != `{"q":"x"}` {
		t.Fatalf("completed output wiped the streamed turn: %#v", message)
	}
	if usage.InputTokens != 3 || usage.OutputTokens != 4 {
		t.Fatalf("unexpected usage: %#v", usage)
	}
}

func TestResponseStreamRejectsPrematureEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-2\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg-2\",\"content_index\":0,\"delta\":\"partial\"}\n")
	}))
	defer server.Close()

	_, _, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err == nil {
		t.Fatal("stream without a terminal event should fail")
	}
}

func TestResponseStreamIncompleteUsesFinalSnapshot(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"response.incomplete","response":{"id":"resp-10","status":"incomplete","output":[{"type":"message","id":"msg-10","status":"incomplete","content":[{"type":"output_text","text":"partial"}]}],"usage":{"input_tokens":3,"output_tokens":5}}}`+"\n")
	}))
	defer server.Close()

	message, usage, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("incomplete response is a valid terminal response: %v", err)
	}
	if message.Id != "msg-10" || len(message.Parts) != 1 || message.Parts[0].Content != "partial" || message.Parts[0].Status != spec.StatusIncomplete {
		t.Fatalf("unexpected incomplete snapshot: %#v", message)
	}
	if usage.InputTokens != 3 || usage.OutputTokens != 5 {
		t.Fatalf("unexpected usage: %#v", usage)
	}
}

func TestResponseStreamCompletedOnlyUsesParsedMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"resp-9\",\"output\":[{\"type\":\"message\",\"id\":\"msg-9\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":\"done\"}]}],\"usage\":{\"input_tokens\":1,\"output_tokens\":2}}}\n")
	}))
	defer server.Close()

	message, usage, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream response: %v", err)
	}
	if message.Id != "msg-9" || len(message.Parts) != 1 || message.Parts[0].Content != "done" {
		t.Fatalf("completed snapshot was dropped: %#v", message)
	}
	if usage.InputTokens != 1 || usage.OutputTokens != 2 {
		t.Fatalf("unexpected usage: %#v", usage)
	}
}

func TestResponseStreamSkipsNonTextContentIndex(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.created\",\"response\":{\"id\":\"resp-1\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.added\",\"item_id\":\"msg-1\",\"content_index\":0,\"part\":{\"type\":\"refusal\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.done\",\"item_id\":\"msg-1\",\"content_index\":0,\"part\":{\"type\":\"refusal\",\"refusal\":\"no\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.added\",\"item_id\":\"msg-1\",\"content_index\":1,\"part\":{\"type\":\"output_text\"}}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.output_text.delta\",\"item_id\":\"msg-1\",\"content_index\":1,\"delta\":\"hello\"}\n")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.content_part.done\",\"item_id\":\"msg-1\",\"content_index\":1,\"part\":{\"type\":\"output_text\",\"text\":\"hello\"}}\n")
		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"id":"resp-1","output":[]}}`+"\n")
	}))
	defer server.Close()

	emitter := &messageEmitter{}
	message, _, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		emitter,
	)
	if err != nil {
		t.Fatalf("stream response: %v", err)
	}
	var completed []emittedMessagePart
	for _, update := range emitter.updates {
		if update.part.Status == spec.StatusCompleted {
			completed = append(completed, update)
		}
	}
	if len(completed) != 2 || completed[0].id != "msg-1" || completed[0].index != 0 || completed[0].part.Class != spec.ClassRefusal || completed[0].part.Content != "no" || completed[1].index != 1 || completed[1].part.Content != "hello" {
		t.Fatalf("refusal and text parts were not preserved: %#v", completed)
	}
	if len(message.Parts) != 2 || message.Parts[0].Class != spec.ClassRefusal || message.Parts[1].Content != "hello" {
		t.Fatalf("unexpected message: %#v", message)
	}
}

func TestResponseOutputItemToMessageReadsOutputText(t *testing.T) {
	parts := (response{}).partsFromOutputItem(map[string]any{
		"type":   "message",
		"id":     "msg-1",
		"status": "completed",
		"content": []any{
			map[string]any{
				"type": "output_text",
				"text": "hello",
			},
		},
	})
	if len(parts) != 1 {
		t.Fatalf("unexpected part count: %d", len(parts))
	}
	if parts[0].Content != "hello" || parts[0].Status != spec.StatusCompleted || parts[0].Type != spec.TextMessage {
		t.Fatalf("unexpected part: %#v", parts[0])
	}
}

func TestResponseOutputItemToMessageKeepsRefusalAndText(t *testing.T) {
	parts := (response{}).partsFromOutputItem(map[string]any{
		"type":   "message",
		"id":     "msg-1",
		"status": "completed",
		"content": []any{
			map[string]any{"type": "refusal", "refusal": "no"},
			map[string]any{"type": "output_text", "text": "hello"},
		},
	})
	if len(parts) != 2 || parts[0].Content != "no" || parts[0].Class != spec.ClassRefusal || parts[1].Content != "hello" || parts[1].Class != spec.ClassDefault {
		t.Fatalf("unexpected parts: %#v", parts)
	}
}

func TestResponseParseResKeepsMessagesAndPrefersRemoteIndex(t *testing.T) {
	message, _, _ := (response{}).parseRes(map[string]any{
		"output": []any{
			map[string]any{
				"type":   "message",
				"id":     "msg-1",
				"status": "completed",
				"content": []any{
					map[string]any{"type": "output_text", "index": float64(7), "text": "first"},
					map[string]any{"type": "output_text", "text": "second"},
				},
			},
		},
	})
	if message.Id != "msg-1" || len(message.Parts) != 2 {
		t.Fatalf("unexpected message: %#v", message)
	}
	if message.Parts[0].Content != "first" || message.Parts[1].Content != "second" {
		t.Fatalf("part order was not preserved: %#v", message.Parts)
	}
}

func TestOpenAIInputTokensExcludeCachedRead(t *testing.T) {
	_, usage, _ := (response{}).parseRes(map[string]any{
		"usage": map[string]any{
			"input_tokens":         float64(100),
			"output_tokens":        float64(1),
			"input_tokens_details": map[string]any{"cached_tokens": float64(40)},
		},
	})
	if usage.InputTokens != 60 || usage.CacheReadInputTokens != 40 || usage.OutputTokens != 1 {
		t.Fatalf("response usage: %#v", usage)
	}
	_, usage, _ = (completion{}).parseRes(map[string]any{
		"usage": map[string]any{
			"prompt_tokens":         float64(100),
			"completion_tokens":     float64(2),
			"prompt_tokens_details": map[string]any{"cached_tokens": float64(40)},
		},
	})
	if usage.InputTokens != 60 || usage.CacheReadInputTokens != 40 || usage.OutputTokens != 2 {
		t.Fatalf("completion usage: %#v", usage)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"usage":{"prompt_tokens":100,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":40}}}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()
	_, usage, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream usage: %v", err)
	}
	if usage.InputTokens != 60 || usage.CacheReadInputTokens != 40 || usage.OutputTokens != 3 {
		t.Fatalf("stream usage: %#v", usage)
	}
}

func TestResponseParseResDoesNotPrependEmptyMessage(t *testing.T) {
	message, _, _ := (response{}).parseRes(map[string]any{
		"output": []any{
			map[string]any{
				"type":   "message",
				"id":     "msg-1",
				"status": "completed",
				"content": []any{
					map[string]any{
						"type": "output_text",
						"text": "hello",
					},
				},
			},
		},
	})
	if len(message.Parts) != 1 || message.Parts[0].Content != "hello" {
		t.Fatalf("unexpected message: %#v", message)
	}
}

func TestResponseParseResDoesNotUseResponseOrFunctionItemIDAsMessageID(t *testing.T) {
	message, _, _ := (response{}).parseRes(map[string]any{
		"id": "resp-1",
		"output": []any{
			map[string]any{
				"id":        "fc-1",
				"type":      "function_call",
				"status":    "completed",
				"name":      "search",
				"arguments": "{}",
				"call_id":   "call-1",
			},
		},
	})
	if message.Id != "" || len(message.Parts) != 1 || message.Parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("response or function item ID was misused: %#v", message)
	}
}

func TestResponseMessagesToInputReplaysAssistantMessageID(t *testing.T) {
	input, err := (response{}).messagesToInput([]spec.Message{{
		Id:   "msg-1",
		Role: spec.RoleAssistant,
		Parts: []spec.Part{
			{Type: spec.TextMessage, Content: "hello"},
			{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: "{}"}},
			{Type: spec.TextMessage, Content: "after"},
		},
	}})
	if err != nil {
		t.Fatalf("serialize assistant history: %v", err)
	}
	if len(input) != 3 || input[0]["id"] != "msg-1" || input[1]["call_id"] != "call-1" {
		t.Fatalf("assistant and tool call identifiers were not preserved: %#v", input)
	}
	if _, exists := input[2]["id"]; exists {
		t.Fatalf("assistant item ID was repeated: %#v", input)
	}
}

func TestOpenAIMaxTokensUsesAPISpecificField(t *testing.T) {
	maxTokens := 128
	responseBody, err := (response{OpenAI: OpenAI{maxTokens: &maxTokens}}).buildBody(nil)
	if err != nil {
		t.Fatalf("build response body: %v", err)
	}
	if responseBody["max_output_tokens"] != maxTokens || responseBody["max_completion_tokens"] != nil {
		t.Fatalf("unexpected response token fields: %#v", responseBody)
	}
	completionBody, err := (completion{OpenAI: OpenAI{maxTokens: &maxTokens}}).buildBody(nil)
	if err != nil {
		t.Fatalf("build completion body: %v", err)
	}
	if completionBody["max_completion_tokens"] != maxTokens || completionBody["max_output_tokens"] != nil {
		t.Fatalf("unexpected completion token fields: %#v", completionBody)
	}
}

func TestOpenAIThinkingUsesAPISpecificField(t *testing.T) {
	responseBody, err := (response{OpenAI: OpenAI{thinking: "high"}}).buildBody(nil)
	if err != nil {
		t.Fatalf("build response body: %v", err)
	}
	reasoning, _ := responseBody["reasoning"].(map[string]any)
	if reasoning["effort"] != "high" || responseBody["reasoning_effort"] != nil {
		t.Fatalf("unexpected response thinking: %#v", responseBody)
	}
	completionBody, err := (completion{OpenAI: OpenAI{thinking: "low"}}).buildBody(nil)
	if err != nil {
		t.Fatalf("build completion body: %v", err)
	}
	if completionBody["reasoning_effort"] != "low" || completionBody["reasoning"] != nil {
		t.Fatalf("unexpected completion thinking: %#v", completionBody)
	}
	plain, err := (response{}).buildBody(nil)
	if err != nil {
		t.Fatalf("build plain body: %v", err)
	}
	if _, exists := plain["reasoning"]; exists {
		t.Fatalf("thinking sent when unset: %#v", plain["reasoning"])
	}
}

func TestOpenAIToolsReturnsCopy(t *testing.T) {
	llm := OpenAI{tools: []spec.ToolDef{{Name: "search"}}}
	got := llm.Tools()
	if len(got) != 1 || got[0].Name != "search" {
		t.Fatalf("unexpected tools: %#v", got)
	}
	got[0].Name = "changed"
	got = append(got, spec.ToolDef{Name: "extra"})
	if len(llm.tools) != 1 || llm.tools[0].Name != "search" {
		t.Fatalf("Tools changed the model tools: %#v", llm.tools)
	}
	if (OpenAI{}).Tools() != nil {
		t.Fatal("empty model should return nil tools")
	}
}

func TestChatCompletionStreamKeepsEveryToolCallInChunk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-1","choices":[{"index":0,"delta":{"content":"before call","tool_calls":[{"index":0,"type":"function","function":{"name":"fir","arguments":"{"}},{"index":1,"id":"call-2","type":"function","function":{"name":"second","arguments":"{}"}}]},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"st","arguments":"}"}}]},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()

	message, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream completion: %v", err)
	}
	if len(message.Parts) != 3 || message.Parts[0].Type != spec.TextMessage || message.Parts[0].Content != "before call" || message.Parts[1].ToolCall.Id != "call-1" || message.Parts[1].ToolCall.Type != "function" || message.Parts[1].ToolCall.Name != "first" || message.Parts[2].ToolCall.Type != "function" || message.Parts[1].ToolCall.Arguments != "{}" || message.Parts[2].ToolCall.Id != "call-2" {
		t.Fatalf("tool-call deltas were dropped: %#v", message.Parts)
	}
}

func TestChatCompletionAssistantHistoryUsesTextAndRejectsFiles(t *testing.T) {
	llm := completion{}
	block, err := llm.inputContent(spec.RoleAssistant, spec.Part{Type: spec.TextMessage, Content: "hello"})
	if err != nil || block["type"] != "text" {
		t.Fatalf("assistant text used an invalid content type: %#v, %v", block, err)
	}
	if _, err = llm.inputContent(spec.RoleUser, spec.Part{Type: spec.FileMessage, Content: "https://example.com/file"}); err == nil {
		t.Fatal("chat completions should reject unsupported file input")
	}
}

func TestChatCompletionReplayKeepsRefusalOnMessage(t *testing.T) {
	llm := completion{}
	msgs, err := llm.messagesToInput([]spec.Message{{
		Role: spec.RoleAssistant,
		Parts: []spec.Part{
			{Type: spec.TextMessage, Content: "hello"},
			{Type: spec.TextMessage, Class: spec.ClassRefusal, Content: "no"},
		},
	}})
	if err != nil {
		t.Fatalf("replay refusal: %v", err)
	}
	content, _ := msgs[0]["content"].([]map[string]any)
	if msgs[0]["refusal"] != "no" || len(content) != 1 || content[0]["type"] != "text" || content[0]["text"] != "hello" {
		t.Fatalf("refusal mixed into content: %#v", msgs[0])
	}
	only, err := llm.messagesToInput([]spec.Message{{
		Role:  spec.RoleAssistant,
		Parts: []spec.Part{{Type: spec.TextMessage, Class: spec.ClassRefusal, Content: "no"}},
	}})
	if err != nil {
		t.Fatalf("replay refusal only: %v", err)
	}
	if _, exists := only[0]["content"]; exists || only[0]["refusal"] != "no" {
		t.Fatalf("refusal-only message: %#v", only[0])
	}
}

func TestChatCompletionChoicePreservesRefusalAndIncompleteStatus(t *testing.T) {
	message := (completion{}).completionChoiceMessage(map[string]any{
		"finish_reason": "content_filter",
		"message":       map[string]any{"refusal": "no"},
	})
	if len(message.Parts) != 1 || message.Parts[0].Class != spec.ClassRefusal || message.Parts[0].Status != spec.StatusIncomplete {
		t.Fatalf("unexpected refusal part: %#v", message.Parts)
	}
}

func TestResponseStreamFailureReturnsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"type":"response.failed","response":{"error":{"message":"failed"}}}`+"\n")
	}))
	defer server.Close()

	_, _, _, err := (response{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err == nil {
		t.Fatal("failed response event should return an error")
	}
}

func TestChatCompletionStreamRejectsPrematureEOF(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-2","choices":[{"index":0,"delta":{"content":"partial"},"finish_reason":null}]}`+"\n")
	}))
	defer server.Close()

	_, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err == nil {
		t.Fatal("stream without [DONE] should fail")
	}
}

func TestOpenAIStreamsRejectHTTPErrorResponses(t *testing.T) {
	for _, test := range []struct {
		name string
		call func(string) error
	}{
		{
			name: "responses",
			call: func(addr string) error {
				_, _, _, err := (response{OpenAI: OpenAI{Addr: addr}}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}}, nil)
				return err
			},
		},
		{
			name: "chat completions",
			call: func(addr string) error {
				_, _, _, err := (completion{OpenAI: OpenAI{Addr: addr}}).Call(context.Background(), []spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}}, nil)
				return err
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = io.WriteString(w, `data: {"type":"error","error":{"message":"rate limited"}}`+"\n")
			}))
			defer server.Close()
			if err := test.call(server.URL); err == nil {
				t.Fatal("non-2xx event stream response should fail")
			}
		})
	}
}

func TestChatCompletionStreamIgnoresRoleOnlyChunk(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-3","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()

	message, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream completion: %v", err)
	}
	if message.Id != "chat-3" || message.Role != spec.RoleAssistant || len(message.Parts) != 0 {
		t.Fatalf("role-only chunk created an output part: %#v", message)
	}
}

func TestChatCompletionStreamIgnoresNullContentAndKeepsFinalText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-null","choices":[{"index":0,"delta":{"content":null,"tool_calls":[{"index":0,"id":"call-1","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-end","choices":[{"index":0,"delta":{"content":"end"},"finish_reason":"stop"}]}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()
	message, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream completion: %v", err)
	}
	if len(message.Parts) != 2 || message.Parts[0].Type != spec.ToolCallMessage || message.Parts[1].Content != "end" || message.Parts[1].Status != spec.StatusCompleted {
		t.Fatalf("null content or final text was mishandled: %#v", message.Parts)
	}
}

func TestChatCompletionStreamIgnoresEmptyContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-empty","choices":[{"index":0,"delta":{"content":"","tool_calls":[{"index":0,"id":"call-1","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-empty","choices":[{"index":0,"delta":{"content":"end"},"finish_reason":"stop"}]}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()
	message, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream completion: %v", err)
	}
	if len(message.Parts) != 2 || message.Parts[0].Type != spec.ToolCallMessage || message.Parts[0].ToolCall.Id != "call-1" || message.Parts[1].Content != "end" {
		t.Fatalf("empty content reordered the turn: %#v", message.Parts)
	}
	replay, err := (completion{}).messagesToInput([]spec.Message{{
		Role:  spec.RoleAssistant,
		Parts: message.Parts[:1],
	}})
	if err != nil {
		t.Fatalf("replay tool call: %v", err)
	}
	if _, exists := replay[0]["content"]; exists {
		t.Fatalf("empty content was replayed: %#v", replay[0])
	}
}

func TestChatCompletionStreamStartsTextAfterToolCall(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"id":"chat-order","choices":[{"index":0,"delta":{"content":"hel"},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-order","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-order","choices":[{"index":0,"delta":{"refusal":"no"},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-order","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call-1","function":{"name":"lookup","arguments":"{}"}}]},"finish_reason":null}]}`+"\n")
		_, _ = io.WriteString(w, `data: {"id":"chat-order","choices":[{"index":0,"delta":{"content":"after"},"finish_reason":"stop"}]}`+"\n")
		_, _ = io.WriteString(w, "data: [DONE]\n")
	}))
	defer server.Close()
	message, _, _, err := (completion{OpenAI: OpenAI{Addr: server.URL}}).Call(
		context.Background(),
		[]spec.Message{{Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "go"}}}},
		nil,
	)
	if err != nil {
		t.Fatalf("stream completion: %v", err)
	}
	if len(message.Parts) != 4 || message.Parts[0].Content != "hello" || message.Parts[1].Class != spec.ClassRefusal || message.Parts[1].Content != "no" || message.Parts[2].Type != spec.ToolCallMessage || message.Parts[3].Content != "after" {
		t.Fatalf("later text returned to the first part: %#v", message.Parts)
	}
}

func TestAudioInputUsesTheAPIShape(t *testing.T) {
	wav := spec.Part{Type: spec.AudioMessage, Content: "data:audio/wav;base64,AAAA"}
	responseBlock, err := (response{}).inputContent(spec.RoleUser, wav)
	if err != nil {
		t.Fatal(err)
	}
	if responseBlock["type"] != "input_audio" || responseBlock["audio_url"] != wav.Content {
		t.Fatalf("responses audio: %#v", responseBlock)
	}
	completionBlock, err := (completion{}).inputContent(spec.RoleUser, wav)
	if err != nil {
		t.Fatal(err)
	}
	audio, _ := completionBlock["input_audio"].(map[string]any)
	if completionBlock["type"] != "input_audio" || audio["data"] != "AAAA" || audio["format"] != "wav" {
		t.Fatalf("chat audio: %#v", completionBlock)
	}

	mpeg := spec.Part{Type: spec.AudioMessage, Content: "data:audio/mpeg;base64,BBBB"}
	responseBlock, err = (response{}).inputContent(spec.RoleUser, mpeg)
	if err != nil || responseBlock["audio_url"] != mpeg.Content {
		t.Fatalf("responses mpeg: %v %#v", err, responseBlock)
	}
	completionBlock, err = (completion{}).inputContent(spec.RoleUser, mpeg)
	if err != nil {
		t.Fatal(err)
	}
	audio, _ = completionBlock["input_audio"].(map[string]any)
	if audio["data"] != "BBBB" || audio["format"] != "mp3" {
		t.Fatalf("chat mpeg: %#v", completionBlock)
	}

	pcm := spec.Part{Type: spec.AudioMessage, Content: "data:audio/pcm;base64,CCCC"}
	if _, err = (response{}).inputContent(spec.RoleUser, pcm); err == nil {
		t.Fatal("responses pcm without sample rate was accepted")
	}
	if _, err = (completion{}).inputContent(spec.RoleUser, pcm); err == nil {
		t.Fatal("chat pcm was accepted")
	}
}
