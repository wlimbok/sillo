package ai

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
)

var capturedLLMInputs sync.Map

type compactorLLM struct {
	inputKey string
	output   []spec.Message
	err      error
}

func (llm compactorLLM) WithTools([]spec.ToolDef) spec.LLM { return llm }

func (llm compactorLLM) WithPrompt(string) spec.LLM { return llm }

func (llm compactorLLM) WithModel(string) spec.LLM { return llm }

func (llm compactorLLM) WithStream(bool) spec.LLM { return llm }

func (llm compactorLLM) WithFormat(jsonschema.Value) spec.LLM { return llm }

func (llm compactorLLM) WithMaxTokens(*int) spec.LLM { return llm }

func (llm compactorLLM) WithTopP(*float64) spec.LLM { return llm }

func (llm compactorLLM) WithTemperature(*float64) spec.LLM { return llm }

func (llm compactorLLM) Prompt() string { return "" }

func (llm compactorLLM) Model() string { return "" }

func (llm compactorLLM) Stream() bool { return false }

func (llm compactorLLM) Format() jsonschema.Value { return nil }

func (llm compactorLLM) MaxTokens() *int { return nil }

func (llm compactorLLM) TopP() *float64 { return nil }

func (llm compactorLLM) Temperature() *float64 { return nil }

func (llm compactorLLM) Tools() []spec.ToolDef { return nil }

func (llm compactorLLM) Call(_ context.Context, input []spec.Message, _ spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	if llm.inputKey != "" {
		capturedLLMInputs.Store(llm.inputKey, append([]spec.Message{}, input...))
	}
	if llm.err != nil {
		return spec.Message{}, spec.Usage{}, nil, llm.err
	}
	if len(llm.output) > 0 {
		return llm.output[0], spec.Usage{}, nil, nil
	}
	return spec.Message{
		Id: "summary", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "summary"}},
	}, spec.Usage{}, nil, nil
}

func runLLMCaller(t *testing.T, llm spec.LLM, messages any) (map[string]*objects.Value, string) {
	t.Helper()
	compiled, err := (&graph.Builder{}).
		AddFuncResource("llm", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return spec.LLMGetter(func() spec.LLM { return llm }), "llmKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"llmKey": "llmKey"},
		}}).
		AddActor("caller", LLMCaller{}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build LLMCaller graph: %v", err)
	}
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{
		Input: map[string]*objects.Value{
			messagesKey: objects.NewValue(messages),
		},
	}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	return output, errorMessage
}

func TestLLMCallerUsesExplicitMessages(t *testing.T) {
	input := []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}}}}
	llm := compactorLLM{output: []spec.Message{{
		Id: "reply", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "world"}},
	}}}
	output, errorMessage := runLLMCaller(t, llm, input)
	if errorMessage != "" {
		t.Fatalf("call LLM: %s", errorMessage)
	}
	message := objects.ValueTo[spec.Message](output[messageKey])
	if len(message.Parts) != 1 || message.Parts[0].Content != "world" {
		t.Fatalf("unexpected LLM output: %#v", message)
	}
}

func TestLLMCallerReadsObjectMessagesThroughInputConversion(t *testing.T) {
	const inputKey = "direct"
	capturedLLMInputs.Delete(inputKey)
	input := []map[string]any{{
		"id": "user", "role": spec.RoleUser,
		"parts": []any{map[string]any{
			"type": spec.TextMessage, "status": spec.StatusCompleted, "content": "hello",
		}},
	}}
	llm := compactorLLM{inputKey: inputKey}
	_, errorMessage := runLLMCaller(t, llm, input)
	if errorMessage != "" {
		t.Fatalf("call LLM: %s", errorMessage)
	}
	captured, exists := capturedLLMInputs.Load(inputKey)
	if !exists {
		t.Fatal("LLM input was not captured")
	}
	llmInput := captured.([]spec.Message)
	if len(llmInput) != 1 || llmInput[0].Id != "user" || llmInput[0].Parts[0].Content != "hello" {
		t.Fatalf("unexpected LLM input: %#v", llmInput)
	}
}

type recordingLLM struct {
	model       string
	prompt      string
	stream      bool
	tools       []spec.ToolDef
	maxTokens   *int
	topP        *float64
	temperature *float64
	format      jsonschema.Value
	seen        *recordingLLM
}

func (llm *recordingLLM) clone() *recordingLLM {
	next := *llm
	next.tools = append([]spec.ToolDef(nil), llm.tools...)
	return &next
}

func (llm *recordingLLM) WithTools(tools []spec.ToolDef) spec.LLM {
	next := llm.clone()
	next.tools = append([]spec.ToolDef(nil), tools...)
	return next
}

func (llm *recordingLLM) WithPrompt(prompt string) spec.LLM {
	next := llm.clone()
	next.prompt = prompt
	return next
}

func (llm *recordingLLM) WithModel(model string) spec.LLM {
	next := llm.clone()
	next.model = model
	return next
}

func (llm *recordingLLM) WithStream(stream bool) spec.LLM {
	next := llm.clone()
	next.stream = stream
	return next
}

func (llm *recordingLLM) WithFormat(format jsonschema.Value) spec.LLM {
	next := llm.clone()
	next.format = format
	return next
}

func (llm *recordingLLM) WithMaxTokens(maxTokens *int) spec.LLM {
	next := llm.clone()
	next.maxTokens = maxTokens
	return next
}

func (llm *recordingLLM) WithTopP(topP *float64) spec.LLM {
	next := llm.clone()
	next.topP = topP
	return next
}

func (llm *recordingLLM) WithTemperature(temperature *float64) spec.LLM {
	next := llm.clone()
	next.temperature = temperature
	return next
}

func (llm *recordingLLM) Prompt() string           { return llm.prompt }
func (llm *recordingLLM) Model() string            { return llm.model }
func (llm *recordingLLM) Stream() bool             { return llm.stream }
func (llm *recordingLLM) Format() jsonschema.Value { return llm.format }
func (llm *recordingLLM) MaxTokens() *int          { return llm.maxTokens }
func (llm *recordingLLM) TopP() *float64           { return llm.topP }
func (llm *recordingLLM) Temperature() *float64    { return llm.temperature }
func (llm *recordingLLM) Tools() []spec.ToolDef    { return append([]spec.ToolDef(nil), llm.tools...) }

func (llm *recordingLLM) Call(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	if llm.seen != nil {
		snap := *llm.clone()
		snap.seen = nil
		*llm.seen = snap
	}
	return spec.Message{
		Id: "reply", Role: spec.RoleAssistant,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "ok"}},
	}, spec.Usage{}, nil, nil
}

func newRecordingBase(seen *recordingLLM) *recordingLLM {
	topP := 0.5
	temperature := 0.2
	maxTokens := 16
	return &recordingLLM{
		model: "base", prompt: "keep", stream: true,
		tools:       []spec.ToolDef{{Name: "search"}, {Name: "calculate"}},
		maxTokens:   &maxTokens,
		topP:        &topP,
		temperature: &temperature,
		seen:        seen,
	}
}

func toolNames(tools []spec.ToolDef) []string {
	names := make([]string, len(tools))
	for i, tool := range tools {
		names[i] = tool.Name
	}
	return names
}

func runRecordingCaller(t *testing.T, llm *recordingLLM, node LLMCaller, extra map[string]*objects.Value) string {
	t.Helper()
	input := map[string]*objects.Value{
		messagesKey: objects.NewValue([]spec.Message{{
			Id: "user", Role: spec.RoleUser,
			Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
		}}),
	}
	for key, value := range extra {
		input[key] = value
	}
	compiled, err := (&graph.Builder{}).
		AddFuncResource("llm", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return spec.LLMGetter(func() spec.LLM { return llm }), "llmKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"llmKey": "llmKey"},
		}}).
		AddActor("caller", node, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build LLMCaller graph: %v", err)
	}
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		if event.Name == graph.NodeErrEvent {
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	return errorMessage
}

func TestLLMCallerOverridesThisCallOnly(t *testing.T) {
	assertBase := func(t *testing.T, base *recordingLLM) {
		t.Helper()
		if base.model != "base" || base.prompt != "keep" || !base.stream {
			t.Fatalf("resource was rewritten: model=%q prompt=%q stream=%v", base.model, base.prompt, base.stream)
		}
		if names := toolNames(base.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
			t.Fatalf("resource tools were rewritten: %#v", names)
		}
		if base.temperature == nil || *base.temperature != 0.2 || base.topP == nil || *base.topP != 0.5 || base.maxTokens == nil || *base.maxTokens != 16 {
			t.Fatalf("resource sampling was rewritten: temperature=%v topP=%v maxTokens=%v", base.temperature, base.topP, base.maxTokens)
		}
	}

	t.Run("omitted", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, nil); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if seen.model != "base" || seen.prompt != "keep" || !seen.stream {
			t.Fatalf("omitted input changed the call: model=%q prompt=%q stream=%v", seen.model, seen.prompt, seen.stream)
		}
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
			t.Fatalf("omitted input changed tools: %#v", names)
		}
	})

	t.Run("present", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		format := jsonschema.Value{"type": "object"}
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, map[string]*objects.Value{
			"model":       objects.NewValue("next"),
			"prompt":      objects.NewValue("added"),
			"stream":      objects.NewValue(false),
			"maxTokens":   objects.NewValue(0),
			"temperature": nil,
			"format":      objects.NewValue(format),
			"tools":       objects.NewValue([]spec.ToolDef{{Name: "lookup"}, {Name: "calculate"}}),
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if seen.model != "next" || seen.prompt != "keep\n\nadded" || seen.stream || seen.format["type"] != "object" {
			t.Fatalf("present input was not applied: model=%q prompt=%q stream=%v format=%v", seen.model, seen.prompt, seen.stream, seen.format)
		}
		if seen.maxTokens == nil || *seen.maxTokens != 0 || seen.temperature == nil || *seen.temperature != 0.2 || seen.topP == nil || *seen.topP != 0.5 {
			t.Fatalf("sampling override mismatch: tokens=%v temperature=%v topP=%v", seen.maxTokens, seen.temperature, seen.topP)
		}
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate", "lookup"}) {
			t.Fatalf("tools were not appended: %#v", names)
		}
	})

	t.Run("allowedTools", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, map[string]*objects.Value{
			"allowedTools": objects.NewValue([]string{"calculate"}),
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"calculate"}) {
			t.Fatalf("allowedTools did not filter resource tools: %#v", names)
		}
	})

	t.Run("toolsAndAllowed", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, map[string]*objects.Value{
			"tools":        objects.NewValue([]spec.ToolDef{{Name: "lookup"}, {Name: "calculate"}}),
			"allowedTools": objects.NewValue([]string{"lookup"}),
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"lookup"}) {
			t.Fatalf("allowedTools did not filter the replacement list: %#v", names)
		}
	})

	t.Run("emptyAllowed", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, map[string]*objects.Value{
			"allowedTools": objects.NewValue([]string{}),
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if len(seen.tools) != 0 {
			t.Fatalf("empty allowedTools kept tools: %#v", seen.tools)
		}
	})

	t.Run("nilAllowed", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		if errorMessage := runRecordingCaller(t, base, LLMCaller{}, map[string]*objects.Value{
			"allowedTools": nil,
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
			t.Fatalf("nil allowedTools changed tools: %#v", names)
		}
	})

	t.Run("struct", func(t *testing.T) {
		var seen recordingLLM
		base := newRecordingBase(&seen)
		model := "from-node"
		prompt := ""
		stream := false
		maxTokens := 0
		temperature := 0.1
		if errorMessage := runRecordingCaller(t, base, LLMCaller{
			Model:        &model,
			Prompt:       &prompt,
			Stream:       &stream,
			MaxTokens:    &maxTokens,
			Temperature:  &temperature,
			Tools:        []spec.ToolDef{{Name: "lookup"}, {Name: "other"}},
			AllowedTools: []string{"lookup"},
		}, map[string]*objects.Value{
			"model":       objects.NewValue("from-input"),
			"temperature": nil,
		}); errorMessage != "" {
			t.Fatalf("call LLM: %s", errorMessage)
		}
		assertBase(t, base)
		if seen.model != "from-input" || seen.prompt != "keep" || seen.stream || seen.temperature == nil || *seen.temperature != 0.1 {
			t.Fatalf("struct fields were not applied: model=%q prompt=%q stream=%v temperature=%v", seen.model, seen.prompt, seen.stream, seen.temperature)
		}
		if seen.maxTokens == nil || *seen.maxTokens != 0 || seen.topP == nil || *seen.topP != 0.5 {
			t.Fatalf("struct sampling mismatch: tokens=%v topP=%v", seen.maxTokens, seen.topP)
		}
		if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"lookup"}) {
			t.Fatalf("struct tools were not filtered: %#v", names)
		}
	})
}

type fixedTool struct {
	parts []spec.Part
}

func (fixedTool) Def() spec.ToolDef { return spec.ToolDef{} }

func (tool fixedTool) Call(context.Context, string) []spec.Part {
	return append([]spec.Part(nil), tool.parts...)
}

func TestToolCallerReturnsPartsForOneCall(t *testing.T) {
	call := spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{"query":"weather"}`}
	compiled, err := (&graph.Builder{}).
		AddActor("caller", ToolCaller{Tool: func(name string) spec.Tool {
			if name != "lookup" {
				return nil
			}
			return fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "sunny"}, {Type: spec.TextMessage, Content: "warm"}}}
		}}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"toolCall": objects.NewValue(call),
	}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	if errorMessage != "" {
		t.Fatalf("call tool: %s", errorMessage)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 2 || parts[0].Content != "sunny" || parts[1].Content != "warm" || parts[0].ToolCall.Id != call.Id || parts[1].ToolCall.Id != call.Id {
		t.Fatalf("unexpected tool parts: %#v", parts)
	}
}

func TestToolCallerReturnsEmptyResultToModel(t *testing.T) {
	call := spec.ToolCall{Id: "call-empty", Name: "lookup", Arguments: `{}`}
	compiled, err := (&graph.Builder{}).
		AddActor("caller", ToolCaller{Tool: func(name string) spec.Tool {
			if name != "lookup" {
				return nil
			}
			return fixedTool{}
		}}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"toolCall": objects.NewValue(call),
	}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	if errorMessage != "" {
		t.Fatalf("empty tool result: %s", errorMessage)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != "" || parts[0].ToolCall.Id != call.Id {
		t.Fatalf("unexpected empty tool result: %#v", parts)
	}
}

func TestToolCallerUsesNodeToolCall(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddActor("caller", ToolCaller{
			ToolCall: spec.ToolCall{Id: "call-default", Name: "lookup", Arguments: `{"query":"weather"}`},
			Tool: func(name string) spec.Tool {
				switch name {
				case "lookup":
					return fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "sunny"}}}
				case "other":
					return fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "other"}}}
				default:
					return nil
				}
			},
		}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	launch := func(input map[string]*objects.Value) ([]spec.Part, string) {
		t.Helper()
		var output map[string]*objects.Value
		var errorMessage string
		_ = compiled.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
			switch event.Name {
			case graph.EndEvent:
				output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			case graph.NodeErrEvent:
				for _, value := range event.Data {
					failure := objects.ValueTo[map[string]*objects.Value](value)
					errorMessage = objects.ValueTo[string](failure["message"])
				}
			}
		})
		if errorMessage != "" {
			return nil, errorMessage
		}
		return objects.ValueTo[[]spec.Part](output[partsKey]), ""
	}
	parts, errorMessage := launch(nil)
	if errorMessage != "" {
		t.Fatalf("default tool call: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "sunny" || parts[0].ToolCall.Id != "call-default" {
		t.Fatalf("default tool call: %#v", parts)
	}
	parts, errorMessage = launch(map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-input", Name: "other", Arguments: `{}`}),
	})
	if errorMessage != "" {
		t.Fatalf("input tool call: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "other" || parts[0].ToolCall.Id != "call-input" {
		t.Fatalf("input tool call: %#v", parts)
	}
	parts, errorMessage = launch(map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{}),
	})
	if errorMessage != "" {
		t.Fatalf("zero tool call: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "" {
		t.Fatalf("zero tool call: %#v", parts)
	}
}

func TestToolCallerToolGetterLooksUpByName(t *testing.T) {
	table := map[string]spec.Tool{}
	caller := ToolCaller{
		Tool:    func(name string) spec.Tool { return table[name] },
		ToolKey: "ignored",
	}
	input := map[string]*objects.Value{"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`})}
	output, err := caller.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("empty lookup: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("empty lookup: %#v", parts)
	}
	table["lookup"] = fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "sunny"}}}
	output, err = caller.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("updated lookup: %v", err)
	}
	parts = objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 || parts[0].Content != "sunny" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("updated lookup: %#v", parts)
	}
}

func TestToolCallerWithoutLookupReturnsNotFound(t *testing.T) {
	caller := ToolCaller{ToolKey: "missing"}
	output, err := caller.Perform(context.Background(), map[string]*objects.Value{
		"toolKey":  objects.NewValue(""),
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}),
	})
	if err != nil {
		t.Fatalf("empty toolKey: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("empty toolKey: %#v", parts)
	}
	output, err = ToolCaller{}.Perform(context.Background(), map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-2", Name: "lookup"}),
	})
	if err != nil {
		t.Fatalf("absent toolKey: %v", err)
	}
	parts = objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "call-2" {
		t.Fatalf("absent toolKey: %#v", parts)
	}
}

func launchToolCaller(t *testing.T, compiled *graph.Graph, input map[string]*objects.Value) ([]spec.Part, string) {
	t.Helper()
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	if errorMessage != "" {
		return nil, errorMessage
	}
	return objects.ValueTo[[]spec.Part](output[partsKey]), ""
}

func TestToolCallerUsesToolKeyResource(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddFuncResource("tools", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return spec.ToolGetter(func(name string) spec.Tool {
				if name != "lookup" {
					return nil
				}
				return fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "from-resource"}}}
			}), "toolKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolKey": "toolKey"},
		}}).
		AddActor("caller", ToolCaller{ToolKey: "other"}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	parts, errorMessage := launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}),
	})
	if errorMessage != "" {
		t.Fatalf("resource tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "from-resource" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("resource tool: %#v", parts)
	}
	parts, errorMessage = launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-2", Name: "missing", Arguments: `{}`}),
	})
	if errorMessage != "" {
		t.Fatalf("nil tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "call-2" {
		t.Fatalf("nil tool: %#v", parts)
	}
}

func TestToolCallerMissingResourceIsNodeError(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddActor("caller", ToolCaller{ToolKey: "missing"}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	_, errorMessage := launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup"}),
	})
	if !strings.Contains(errorMessage, "resource input not found") {
		t.Fatalf("missing resource: %q", errorMessage)
	}
}

func TestToolCallerWrongResourceTypeIsNodeError(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddFuncResource("tools", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return "not-a-func", "toolKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolKey": "toolKey"},
		}}).
		AddActor("caller", ToolCaller{}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	_, errorMessage := launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup"}),
	})
	if !strings.Contains(errorMessage, "is not spec.ToolGetter") {
		t.Fatalf("wrong resource type: %q", errorMessage)
	}
}

func TestToolCallerNilResourceFuncIsNodeError(t *testing.T) {
	compiled, err := (&graph.Builder{}).
		AddFuncResource("tools", func(context.Context, map[string]*objects.Value) (any, string, error) {
			var lookup spec.ToolGetter
			return lookup, "toolKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolKey": "toolKey"},
		}}).
		AddActor("caller", ToolCaller{}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build ToolCaller graph: %v", err)
	}
	_, errorMessage := launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup"}),
	})
	if !strings.Contains(errorMessage, "returned nil") {
		t.Fatalf("nil func: %q", errorMessage)
	}
}

func compileToolDefsCaller(t *testing.T, defs spec.ToolDefsGetter, node LLMCaller, dropKey bool) *graph.Graph {
	t.Helper()
	toKey := "toolDefsKey"
	if dropKey {
		toKey = ""
	}
	compiled, err := (&graph.Builder{}).
		AddFuncResource("defs", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return defs, "toolDefsKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolDefsKey": toKey},
		}}).
		AddActor("caller", node, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build LLMCaller graph: %v", err)
	}
	return compiled
}

func launchCallerError(t *testing.T, compiled *graph.Graph, extra map[string]*objects.Value) string {
	t.Helper()
	input := map[string]*objects.Value{
		messagesKey: objects.NewValue([]spec.Message{{
			Id: "user", Role: spec.RoleUser,
			Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
		}}),
	}
	for key, value := range extra {
		input[key] = value
	}
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		if event.Name == graph.NodeErrEvent {
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	return errorMessage
}

func TestLLMCallerUsesToolDefsKey(t *testing.T) {
	defs := []spec.ToolDef{{Name: "lookup"}}
	var calls int
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled := compileToolDefsCaller(t, func() []spec.ToolDef {
		calls++
		return append([]spec.ToolDef(nil), defs...)
	}, LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "other"}, false)
	if errorMessage := launchCallerError(t, compiled, nil); errorMessage != "" {
		t.Fatalf("tool defs: %s", errorMessage)
	}
	if calls != 1 {
		t.Fatalf("tool defs calls: %d", calls)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate", "lookup"}) {
		t.Fatalf("tool defs: %#v", names)
	}
	if names := toolNames(base.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
		t.Fatalf("resource tools were rewritten: %#v", names)
	}
	defs = []spec.ToolDef{{Name: "lookup", Description: "first"}, {Name: "lookup", Description: "second"}}
	if errorMessage := launchCallerError(t, compiled, nil); errorMessage != "" {
		t.Fatalf("duplicate tool defs: %s", errorMessage)
	}
	if calls != 2 || !reflect.DeepEqual(toolNames(seen.tools), []string{"search", "calculate", "lookup"}) || seen.tools[2].Description != "second" {
		t.Fatalf("later def was not kept: calls=%d tools=%#v", calls, seen.tools)
	}
	defs = []spec.ToolDef{{Name: "later"}}
	if errorMessage := launchCallerError(t, compiled, nil); errorMessage != "" {
		t.Fatalf("later tool defs: %s", errorMessage)
	}
	if calls != 3 {
		t.Fatalf("later tool defs calls: %d", calls)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate", "later"}) {
		t.Fatalf("later tool defs: %#v", names)
	}
}

func TestLLMCallerToolDefsKeyFiltersAllowedTools(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled := compileToolDefsCaller(t, func() []spec.ToolDef {
		return []spec.ToolDef{{Name: "lookup"}, {Name: "other"}}
	}, LLMCaller{LLM: func() spec.LLM { return base }}, false)
	if errorMessage := launchCallerError(t, compiled, map[string]*objects.Value{
		"allowedTools": objects.NewValue([]string{"lookup"}),
	}); errorMessage != "" {
		t.Fatalf("allowed tool defs: %s", errorMessage)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"lookup"}) {
		t.Fatalf("allowed tool defs: %#v", names)
	}
	if names := toolNames(base.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
		t.Fatalf("resource tools were rewritten: %#v", names)
	}
}

func TestLLMCallerMergesToolDefsKeyWithTools(t *testing.T) {
	var calls int
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled := compileToolDefsCaller(t, func() []spec.ToolDef {
		calls++
		return []spec.ToolDef{{Name: "from-defs"}, {Name: "shared", Description: "from-defs"}}
	}, LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "defs"}, false)
	if errorMessage := launchCallerError(t, compiled, map[string]*objects.Value{
		"tools": objects.NewValue([]spec.ToolDef{{Name: "shared", Description: "from-input"}, {Name: "from-input"}}),
	}); errorMessage != "" {
		t.Fatalf("merge tools: %s", errorMessage)
	}
	if calls != 1 {
		t.Fatalf("merge tools calls: %d", calls)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate", "from-defs", "shared", "from-input"}) || seen.tools[3].Description != "from-input" {
		t.Fatalf("merge tools: %#v", seen.tools)
	}
	if names := toolNames(base.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
		t.Fatalf("resource tools were rewritten: %#v", names)
	}
	if errorMessage := launchCallerError(t, compiled, map[string]*objects.Value{
		"tools":        objects.NewValue([]spec.ToolDef{{Name: "from-input"}, {Name: "other"}}),
		"allowedTools": objects.NewValue([]string{"from-defs", "from-input"}),
	}); errorMessage != "" {
		t.Fatalf("merge allowed: %s", errorMessage)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"from-defs", "from-input"}) {
		t.Fatalf("merge allowed: %#v", names)
	}
}

func TestLLMCallerToolDefsKeyDefaultsFromField(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled := compileToolDefsCaller(t, func() []spec.ToolDef {
		return []spec.ToolDef{{Name: "from-field"}}
	}, LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "defs"}, true)
	if errorMessage := launchCallerError(t, compiled, nil); errorMessage != "" {
		t.Fatalf("field tool defs: %s", errorMessage)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate", "from-field"}) {
		t.Fatalf("field tool defs: %#v", names)
	}
}

func TestLLMCallerNilToolDefsGetterIsNodeError(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	var lookup spec.ToolDefsGetter
	compiled := compileToolDefsCaller(t, lookup, LLMCaller{LLM: func() spec.LLM { return base }}, false)
	if errorMessage := launchCallerError(t, compiled, nil); !strings.Contains(errorMessage, "returned nil") {
		t.Fatalf("nil tool defs: %q", errorMessage)
	}
}

func TestLLMCallerMissingToolDefsResourceIsNodeError(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled, err := (&graph.Builder{}).
		AddActor("caller", LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "missing"}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build LLMCaller graph: %v", err)
	}
	errorMessage := launchCallerError(t, compiled, nil)
	if !strings.Contains(errorMessage, "resource input not found") {
		t.Fatalf("missing tool defs: %q", errorMessage)
	}
}

func TestLLMCallerWrongToolDefsTypeIsNodeError(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	compiled, err := (&graph.Builder{}).
		AddFuncResource("defs", func(context.Context, map[string]*objects.Value) (any, string, error) {
			return "not-a-func", "toolDefsKey", nil
		}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolDefsKey": "toolDefsKey"},
		}}).
		AddActor("caller", LLMCaller{LLM: func() spec.LLM { return base }}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build LLMCaller graph: %v", err)
	}
	errorMessage := launchCallerError(t, compiled, nil)
	if !strings.Contains(errorMessage, "is not spec.ToolDefsGetter") {
		t.Fatalf("wrong tool defs type: %q", errorMessage)
	}
}

func TestLLMCallerToolDefsKeyWithoutSpirit(t *testing.T) {
	messages := map[string]*objects.Value{
		messagesKey: objects.NewValue([]spec.Message{{
			Id: "user", Role: spec.RoleUser,
			Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
		}}),
	}
	var seen recordingLLM
	base := newRecordingBase(&seen)
	_, err := (LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "defs"}).Perform(context.Background(), messages)
	if err == nil || !strings.Contains(err.Error(), "runtime not initialized") {
		t.Fatalf("missing spirit: %v", err)
	}
	seen = recordingLLM{}
	base = newRecordingBase(&seen)
	if _, err := (LLMCaller{LLM: func() spec.LLM { return base }, ToolDefsKey: "defs"}).Perform(context.Background(), map[string]*objects.Value{
		messagesKey:   messages[messagesKey],
		"toolDefsKey": objects.NewValue(""),
	}); err != nil {
		t.Fatalf("empty toolDefsKey: %v", err)
	}
	if names := toolNames(seen.tools); !reflect.DeepEqual(names, []string{"search", "calculate"}) {
		t.Fatalf("empty toolDefsKey replaced tools: %#v", names)
	}
	seen = recordingLLM{}
	base = newRecordingBase(&seen)
	_, err = (LLMCaller{
		LLM: func() spec.LLM { return base }, ToolDefsKey: "defs", Tools: []spec.ToolDef{{Name: "from-node"}},
	}).Perform(context.Background(), messages)
	if err == nil || !strings.Contains(err.Error(), "runtime not initialized") {
		t.Fatalf("node tools still need toolDefsKey: %v", err)
	}
}

func TestLLMCallerFailsCallByDefault(t *testing.T) {
	input := []spec.Message{{Id: "user", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}}}}
	_, errorMessage := runLLMCaller(t, compactorLLM{err: errors.New("unavailable")}, input)
	if !strings.Contains(errorMessage, "unavailable") {
		t.Fatalf("unexpected LLM call error: %q", errorMessage)
	}
}

func TestLLMCallerUsesGoLLM(t *testing.T) {
	var seen recordingLLM
	base := newRecordingBase(&seen)
	output, err := (LLMCaller{LLM: func() spec.LLM { return base }, LlmKey: "missing"}).Perform(context.Background(), map[string]*objects.Value{
		messagesKey: objects.NewValue([]spec.Message{{
			Id: "user", Role: spec.RoleUser,
			Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
		}}),
		"model": objects.NewValue("next"),
	})
	if err != nil {
		t.Fatalf("call LLM: %v", err)
	}
	message := objects.ValueTo[spec.Message](output[messageKey])
	if len(message.Parts) != 1 || message.Parts[0].Content != "ok" {
		t.Fatalf("unexpected LLM output: %#v", message)
	}
	if seen.model != "next" || base.model != "base" {
		t.Fatalf("overlay: seen=%q base=%q", seen.model, base.model)
	}
}

func TestContextCompactorComponentReturnsCompactedHistory(t *testing.T) {
	initial := make([]spec.Message, 0, 6)
	for i := range 6 {
		initial = append(initial, spec.Message{
			Id: string(rune('a' + i)), Role: spec.RoleUser,
			Parts: []spec.Part{{
				Type: spec.TextMessage, Status: spec.StatusCompleted, Content: string(rune('a' + i)),
			}},
		})
	}
	const inputKey = "compaction"
	capturedLLMInputs.Delete(inputKey)
	output := runContextCompactorComponent(t, initial, 6, 2, compactorLLM{inputKey: inputKey})
	captured, exists := capturedLLMInputs.Load(inputKey)
	if !exists {
		t.Fatal("compaction LLM input was not captured")
	}
	llmInput := captured.([]spec.Message)
	last := llmInput[len(llmInput)-1]
	if len(llmInput) != 5 || last.Role != spec.RoleUser || len(last.Parts) != 1 || last.Parts[0].Content == "" {
		t.Fatalf("compaction instruction must be the final user turn: %#v", llmInput)
	}
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 3 || messages[0].Parts[0].Content != "Conversation summary:\nsummary" || messages[1].Parts[0].Content != "e" || messages[2].Parts[0].Content != "f" {
		t.Fatalf("unexpected compacted history: %#v", messages)
	}
	if !objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentReturnsOriginalHistoryWithoutSummary(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "b"}}},
	}
	output := runContextCompactorComponent(t, initial, 2, 1, compactorLLM{
		output: []spec.Message{{Id: "tool", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.ToolCallMessage}}}},
	})
	if !reflect.DeepEqual(objects.ValueTo[[]spec.Message](output[messagesKey]), initial) {
		t.Fatalf("failed compaction changed messages: %#v", output[messagesKey])
	}
	if objects.ValueTo[bool](output["compacted"]) || !strings.Contains(objects.ValueTo[string](output["reason"]), "no completed summary") {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsHistoryWithMidInstruction(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleDeveloper, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "new instruction"}}},
		{Id: "c", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "c"}}},
	}
	output := runContextCompactorComponent(t, initial, 3, 1, compactorLLM{})
	if !reflect.DeepEqual(objects.ValueTo[[]spec.Message](output[messagesKey]), initial) {
		t.Fatalf("skipped compaction changed messages: %#v", output[messagesKey])
	}
	if objects.ValueTo[bool](output["compacted"]) || !strings.Contains(objects.ValueTo[string](output["reason"]), "system/developer message") {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsHistoryBelowThreshold(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "b"}}},
	}
	output := runContextCompactorComponent(t, initial, 3, 1, compactorLLM{})
	if !reflect.DeepEqual(objects.ValueTo[[]spec.Message](output[messagesKey]), initial) {
		t.Fatalf("below-threshold compaction changed messages: %#v", output[messagesKey])
	}
	if objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "below threshold" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsHistoryWithoutOlderMessages(t *testing.T) {
	initial := []spec.Message{
		{Id: "system", Role: spec.RoleSystem, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "system"}}},
		{Id: "developer", Role: spec.RoleDeveloper, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "developer"}}},
	}
	output := runContextCompactorComponent(t, initial, 2, 1, compactorLLM{})
	if !reflect.DeepEqual(objects.ValueTo[[]spec.Message](output[messagesKey]), initial) {
		t.Fatalf("no-older compaction changed messages: %#v", output[messagesKey])
	}
	if objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "no older messages to compact" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsCompleteToolBatchInOlderHistory(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "call", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup"}}}},
		{Id: "result", Role: spec.RoleTool, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "result", ToolCall: spec.ToolCall{Id: "call-1"}}}},
		{Id: "d", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "d"}}},
		{Id: "e", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "e"}}},
	}
	output := runContextCompactorComponent(t, initial, 5, 1, compactorLLM{})
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 3 || messages[0].Parts[0].Content != "Conversation summary:\nsummary" || messages[1].Id != "d" || messages[2].Id != "e" {
		t.Fatalf("complete tool batch split incorrectly: %#v", messages)
	}
	if !objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsIncompleteToolBatchRecent(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "b"}}},
		{Id: "call", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup"}}}},
		{Id: "d", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "d"}}},
		{Id: "e", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "e"}}},
	}
	output := runContextCompactorComponent(t, initial, 5, 1, compactorLLM{})
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 4 || messages[0].Parts[0].Content != "Conversation summary:\nsummary" || messages[1].Id != "call" || messages[2].Id != "d" || messages[3].Id != "e" {
		t.Fatalf("incomplete tool batch was not kept recent: %#v", messages)
	}
	if !objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentKeepsMultiToolBatchTogether(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "calls", Role: spec.RoleAssistant, Parts: []spec.Part{
			{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup"}},
			{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-2", Name: "lookup"}},
		}},
		{Id: "results", Role: spec.RoleTool, Parts: []spec.Part{
			{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "result-1", ToolCall: spec.ToolCall{Id: "call-1"}},
			{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "result-2", ToolCall: spec.ToolCall{Id: "call-2"}},
		}},
		{Id: "f", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "f"}}},
		{Id: "g", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "g"}}},
	}
	output := runContextCompactorComponent(t, initial, 5, 1, compactorLLM{})
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 3 || messages[0].Parts[0].Content != "Conversation summary:\nsummary" || messages[1].Id != "f" || messages[2].Id != "g" {
		t.Fatalf("multi tool batch split incorrectly: %#v", messages)
	}
	if !objects.ValueTo[bool](output["compacted"]) || objects.ValueTo[string](output["reason"]) != "" {
		t.Fatalf("unexpected compaction status: %#v", output)
	}
}

func TestContextCompactorComponentExtractsSummaryFromMultipleParts(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "b"}}},
		{Id: "c", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "c"}}},
	}
	llm := compactorLLM{output: []spec.Message{{
		Id: "summary", Role: spec.RoleAssistant, Parts: []spec.Part{
			{Type: spec.TextMessage, Class: spec.ClassReasoning, Status: spec.StatusCompleted, Content: "private reasoning"},
			{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "summary one"},
			{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: " and two"},
		},
	}}}
	output := runContextCompactorComponent(t, initial, 3, 1, llm)
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 2 || messages[0].Parts[0].Content != "Conversation summary:\nsummary one and two" || messages[1].Id != "c" {
		t.Fatalf("unexpected compacted multi-part summary: %#v", messages)
	}
}

func TestContextCompactorComponentKeepsIncompleteMultiToolBatchRecent(t *testing.T) {
	initial := []spec.Message{
		{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "a"}}},
		{Id: "b", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "b"}}},
		{Id: "calls", Role: spec.RoleAssistant, Parts: []spec.Part{
			{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup"}},
			{Type: spec.ToolCallMessage, Status: spec.StatusCompleted, ToolCall: spec.ToolCall{Id: "call-2", Name: "lookup"}},
		}},
		{Id: "results", Role: spec.RoleTool, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "result-1", ToolCall: spec.ToolCall{Id: "call-1"}}}},
		{Id: "d", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "d"}}},
		{Id: "e", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "e"}}},
	}
	output := runContextCompactorComponent(t, initial, 6, 1, compactorLLM{})
	messages := objects.ValueTo[[]spec.Message](output[messagesKey])
	if len(messages) != 5 || messages[0].Parts[0].Content != "Conversation summary:\nsummary" || messages[1].Id != "calls" || messages[2].Id != "results" || messages[3].Id != "d" || messages[4].Id != "e" {
		t.Fatalf("incomplete multi-tool batch was not kept recent: %#v", messages)
	}
}

func TestContextSplitBoundaryGraph(t *testing.T) {
	compiled, err := buildContextSplitBoundaryGraph()
	if err != nil {
		t.Fatalf("build boundary graph: %v", err)
	}
	var status string
	var failures []any
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"messages": objects.NewValue([]spec.Message{{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted}}}}),
		"older":    objects.NewValue([]spec.Message{{Id: "a", Role: spec.RoleUser}}),
	}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				failures = append(failures, map[string]any{
					"executor": objects.ValueTo[string](failure["executor"]),
					"message":  objects.ValueTo[string](failure["message"]),
					"stage":    objects.ValueTo[string](failure["stage"]),
				})
			}
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("boundary graph status %q, errors %#v", status, failures)
	}
}

func TestContextSplitBoundaryMessageReducerGraph(t *testing.T) {
	compiled, err := buildContextSplitBoundaryMessageReducerGraph()
	if err != nil {
		t.Fatalf("build boundary reducer graph: %v", err)
	}
	var status string
	var output map[string]*objects.Value
	var failures []any
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"state": objects.NewValue(map[string]any{"split": 3, "boundary": 3, "pending": map[string]any{"call-1": 1}}),
		"item":  objects.NewValue(spec.Message{Id: "a", Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted}}}),
		"index": objects.NewValue(0),
	}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				failures = append(failures, map[string]any{
					"executor": objects.ValueTo[string](failure["executor"]),
					"message":  objects.ValueTo[string](failure["message"]),
					"stage":    objects.ValueTo[string](failure["stage"]),
				})
			}
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("boundary reducer status %q, errors %#v", status, failures)
	}
	state := objects.ValueTo[map[string]any](output["result"])
	pending := objects.ValueTo[map[string]any](objects.NewValue(state["pending"]))
	if state["split"] != 3 || state["boundary"] != 3 || pending["call-1"] != 1 {
		t.Fatalf("unexpected boundary reducer state: %#v", state)
	}
}

func runContextCompactorComponent(t *testing.T, messages []spec.Message, threshold, latest uint, llm spec.LLM) map[string]*objects.Value {
	t.Helper()
	const (
		componentName = "compact"
		promiseAlias  = "contextCompaction"
		trigger       = "trigger"
		promiseName   = "promiseName"
		promiseNode   = "promise"
	)
	payload := map[string]*objects.Value{messagesKey: objects.NewValue(messages)}

	nodeOptions := map[string]*graph.NodeOptions{}
	ensureOptions := func(name string) *graph.NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &graph.NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
	}
	optionsFor := func(name string, options *graph.NodeOptions) *graph.NodeOptions {
		configured := nodeOptions[name]
		if configured == nil {
			return options
		}
		if options == nil {
			return configured
		}
		options.Next = append(options.Next, configured.Next...)
		if len(configured.Keymaps) != 0 {
			if options.Keymaps == nil {
				options.Keymaps = map[string]map[string]string{}
			}
			for target, mapping := range configured.Keymaps {
				options.Keymaps[target] = mapping
			}
		}
		return options
	}
	next(promiseName, []string{promiseNode}...)
	keymap(promiseName, promiseNode, map[string]string{"value": "name"})

	g, err := (&graph.Builder{}).
		AddComponent(componentName, NewContextCompactorComponentFactory(llm, threshold, latest, "")).
		AddActor(trigger, base.Pass{}, optionsFor(trigger, &graph.NodeOptions{Next: []string{trigger + "Router"}})).
		AddFuncRouter(trigger+"Router", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: componentName, As: promiseAlias, Payload: payload},
				{Target: promiseName, Await: []string{promiseAlias}},
			}, nil
		}, &graph.NodeOptions{Next: []string{componentName, promiseName}}).
		AddActor(promiseName, base.Const{Value: promiseAlias}, optionsFor(promiseName, nil)).
		AddActor(promiseNode, runtime.GetPromise{}, optionsFor(promiseNode, nil)).
		SetEntry(trigger, nil).
		SetExit(promiseNode, nil).
		Build("context-compactor-test")
	if err != nil {
		t.Fatalf("build compactor graph: %v", err)
	}
	var status string
	var output map[string]*objects.Value
	nodeErrors := map[string]any{}
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.NodeErrEvent {
			for key, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				nodeErrors[key] = map[string]any{
					"executor": objects.ValueTo[string](failure["executor"]),
					"message":  objects.ValueTo[string](failure["message"]),
					"stage":    objects.ValueTo[string](failure["stage"]),
				}
			}
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run compactor graph: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("compactor graph status: %s errors=%#v", status, nodeErrors)
	}
	return objects.ValueTo[map[string]*objects.Value](output["result"])
}

func TestLLMCallerRequiresLLMGetter(t *testing.T) {
	messages := []spec.Message{{
		Id: "user", Role: spec.RoleUser,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
	}}
	launch := func(resource any) string {
		t.Helper()
		compiled, err := (&graph.Builder{}).
			AddFuncResource("llm", func(context.Context, map[string]*objects.Value) (any, string, error) {
				return resource, "llmKey", nil
			}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
				"caller": {"llmKey": "llmKey"},
			}}).
			AddActor("caller", LLMCaller{Messages: messages}, nil).
			SetEntry("caller", nil).
			SetExit("caller", nil).
			Build()
		if err != nil {
			t.Fatalf("build: %v", err)
		}
		var errorMessage string
		_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
			if event.Name == graph.NodeErrEvent {
				for _, value := range event.Data {
					failure := objects.ValueTo[map[string]*objects.Value](value)
					errorMessage = objects.ValueTo[string](failure["message"])
				}
			}
		})
		return errorMessage
	}
	if got := launch("model"); !strings.Contains(got, "is not spec.LLMGetter") {
		t.Fatalf("wrong type: %q", got)
	}
	if got := launch(spec.LLMGetter(nil)); !strings.Contains(got, "returned nil") {
		t.Fatalf("nil func: %q", got)
	}
	if got := launch(spec.LLMGetter(func() spec.LLM { return nil })); !strings.Contains(got, "returned nil") {
		t.Fatalf("nil model: %q", got)
	}
}

func TestLLMCallerFieldFuncRunsEachCall(t *testing.T) {
	messages := []spec.Message{{
		Id: "user", Role: spec.RoleUser,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
	}}
	input := map[string]*objects.Value{messagesKey: objects.NewValue(messages)}
	var calls int
	current := &slotModel{content: "first"}
	node := LLMCaller{LLM: func() spec.LLM {
		calls++
		return current
	}, LlmKey: "missing"}
	output, err := node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	message := objects.ValueTo[spec.Message](output[messageKey])
	if len(message.Parts) != 1 || message.Parts[0].Content != "first" || calls != 1 {
		t.Fatalf("first: %#v calls=%d", message, calls)
	}
	current = &slotModel{content: "second"}
	output, err = node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	message = objects.ValueTo[spec.Message](output[messageKey])
	if len(message.Parts) != 1 || message.Parts[0].Content != "second" || calls != 2 {
		t.Fatalf("second: %#v calls=%d", message, calls)
	}
	_, err = (LLMCaller{LLM: func() spec.LLM { return nil }, LlmKey: "missing"}).Perform(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), "nil model") {
		t.Fatalf("nil model: %v", err)
	}
}

type panicLLM struct{ compactorLLM }

func (panicLLM) Call(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	panic("boom")
}

func TestLLMCallerKeepsUnexpectedPanicAsNodeError(t *testing.T) {
	_, errText := runLLMCaller(t, panicLLM{}, []spec.Message{{
		Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hello"}},
	}})
	if errText != "boom" {
		t.Fatalf("panic: %s", errText)
	}
}

type sleepingLLM struct{ compactorLLM }

func (sleepingLLM) Call(ctx context.Context, _ []spec.Message, _ spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	graph.GetSpirit(ctx).Sleep(time.Second)
	return spec.Message{
		Id: "after", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "awake"}},
	}, spec.Usage{}, nil, nil
}

func TestLLMCallerSleepStillParks(t *testing.T) {
	started := time.Now()
	output, errText := runLLMCaller(t, sleepingLLM{}, []spec.Message{{
		Role: spec.RoleUser, Parts: []spec.Part{{Type: spec.TextMessage, Content: "hello"}},
	}})
	if errText != "" {
		t.Fatalf("sleep became a node error: %s", errText)
	}
	message := objects.ValueTo[spec.Message](output["message"])
	if message.Parts[0].Content != "awake" {
		t.Fatalf("message: %#v", message)
	}
	if time.Since(started) < time.Second {
		t.Fatalf("caller did not park: %s", time.Since(started))
	}
}
