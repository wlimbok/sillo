package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/llms"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"
)

func mustLLM(t *testing.T, resource any) spec.LLM {
	t.Helper()
	lookup, ok := resource.(spec.LLMGetter)
	if !ok || lookup == nil {
		t.Fatalf("resource: %#v", resource)
	}
	llm := lookup()
	if llm == nil {
		t.Fatal("nil model")
	}
	return llm
}

func TestLLMLoadBuildsConfiguredProvider(t *testing.T) {
	resource, outputKey, err := (LLM{}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue(LLMProviderOpenAI),
		"addr":     objects.NewValue("https://openai.example"),
	})
	if err != nil {
		t.Fatalf("load OpenAI resource: %v", err)
	}
	if outputKey != "llmKey" {
		t.Fatalf("unexpected OpenAI output key: %q", outputKey)
	}
	openAI, ok := mustLLM(t, resource).(llms.OpenAI)
	if !ok || openAI.Addr != "https://openai.example" || openAI.Model() != "" || openAI.Stream() || openAI.Prompt() != "" {
		t.Fatalf("unexpected OpenAI resource: %#v", resource)
	}
	if _, ok := resource.(spec.LLMGetter); !ok {
		t.Fatalf("OpenAI resource is not spec.LLMGetter: %T", resource)
	}

	resource, outputKey, err = (LLM{}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue(LLMProviderAnthropic),
		"addr":     objects.NewValue("https://anthropic.example"),
	})
	if err != nil {
		t.Fatalf("load Anthropic resource: %v", err)
	}
	if outputKey != "llmKey" {
		t.Fatalf("unexpected Anthropic output key: %q", outputKey)
	}
	anthropic, ok := mustLLM(t, resource).(llms.Anthropic)
	if !ok || anthropic.Addr != "https://anthropic.example" || anthropic.Model() != "" || anthropic.Stream() || anthropic.Prompt() != "" {
		t.Fatalf("unexpected Anthropic resource: %#v", resource)
	}
	if _, ok := resource.(spec.LLMGetter); !ok {
		t.Fatalf("Anthropic resource is not spec.LLMGetter: %T", resource)
	}
}

func TestLLMLoadIgnoresWithInputs(t *testing.T) {
	tools := []spec.ToolDef{{Name: "search"}, {Name: "calculate"}}
	resource, _, err := (LLM{}).Load(context.Background(), map[string]*objects.Value{
		"provider":     objects.NewValue(LLMProviderOpenAI),
		"addr":         objects.NewValue("https://openai.example"),
		"model":        objects.NewValue("openai"),
		"stream":       objects.NewValue(true),
		"prompt":       objects.NewValue("ask"),
		"tools":        objects.NewValue(tools),
		"allowedTools": objects.NewValue([]string{"calculate"}),
		"temperature":  objects.NewValue(0.2),
		"maxTokens":    objects.NewValue(16),
	})
	if err != nil {
		t.Fatalf("load OpenAI resource: %v", err)
	}
	openAI := mustLLM(t, resource).(llms.OpenAI)
	if len(openAI.Tools()) != 0 || openAI.Temperature() != nil || openAI.MaxTokens() != nil || openAI.Model() != "" || openAI.Stream() || openAI.Prompt() != "" {
		t.Fatalf("with inputs changed the built client: tools=%#v temperature=%v tokens=%v model=%q stream=%v prompt=%q", openAI.Tools(), openAI.Temperature(), openAI.MaxTokens(), openAI.Model(), openAI.Stream(), openAI.Prompt())
	}
}

func TestLLMLoadValidatesInput(t *testing.T) {
	if _, _, err := (LLM{}).Load(context.Background(), nil); err == nil {
		t.Fatal("missing LLM input accepted")
	}
	if _, _, err := (LLM{}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue("unknown"),
		"addr":     objects.NewValue("https://example.com"),
	}); err == nil {
		t.Fatal("unknown LLM provider accepted")
	}
}

func TestLLMLoadUsesStructDefaultsUntilInputOverrides(t *testing.T) {
	resource, _, err := (LLM{Provider: LLMProviderOpenAI, Addr: "https://from-struct.example", ApiKey: "struct-key"}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("load from struct defaults: %v", err)
	}
	openAI := mustLLM(t, resource).(llms.OpenAI)
	if openAI.Addr != "https://from-struct.example" || openAI.ApiKey != "struct-key" {
		t.Fatalf("struct defaults were not used: %#v", openAI)
	}
	resource, _, err = (LLM{Provider: LLMProviderOpenAI, Addr: "https://from-struct.example"}).Load(context.Background(), map[string]*objects.Value{
		"addr": objects.NewValue("https://input.example"),
	})
	if err != nil {
		t.Fatalf("load with input override: %v", err)
	}
	if got := mustLLM(t, resource).(llms.OpenAI).Addr; got != "https://input.example" {
		t.Fatalf("input did not override struct addr: %q", got)
	}
	resource, _, err = (LLM{
		Provider: LLMProviderOpenAI,
		Addr:     "https://from-struct.example",
		ApiKey:   "struct-key",
	}).Load(context.Background(), map[string]*objects.Value{
		"apiKey": nil,
		"addr":   nil,
	})
	if err != nil {
		t.Fatalf("load with explicit nil: %v", err)
	}
	kept := mustLLM(t, resource).(llms.OpenAI)
	if kept.ApiKey != "struct-key" || kept.Addr != "https://from-struct.example" {
		t.Fatalf("explicit nil did not use the field: %#v", kept)
	}
}

func TestLLMLoadUsesHeaderConfig(t *testing.T) {
	resource, _, err := (LLM{
		Provider:    LLMProviderAnthropic,
		Addr:        "https://anthropic.example",
		ExtraHeader: map[string]string{"X-Trace": "1"},
		BetaFlags:   []string{"flag"},
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("header config: %v", err)
	}
	anthropic := mustLLM(t, resource).(llms.Anthropic)
	if anthropic.ExtraHeader["X-Trace"] != "1" || len(anthropic.BetaFlags) != 1 || anthropic.BetaFlags[0] != "flag" {
		t.Fatalf("header config: %#v", anthropic)
	}
	resource, _, err = (LLM{
		Provider:    LLMProviderAnthropic,
		Addr:        "https://anthropic.example",
		ExtraHeader: map[string]string{},
		BetaFlags:   []string{},
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("empty header config: %v", err)
	}
	anthropic = mustLLM(t, resource).(llms.Anthropic)
	if anthropic.ExtraHeader == nil || len(anthropic.ExtraHeader) != 0 || anthropic.BetaFlags == nil || len(anthropic.BetaFlags) != 0 {
		t.Fatalf("empty header config: %#v %#v", anthropic.ExtraHeader, anthropic.BetaFlags)
	}
	resource, _, err = (LLM{
		Provider:    LLMProviderAnthropic,
		Addr:        "https://anthropic.example",
		ExtraHeader: map[string]string{"X-Trace": "1"},
		BetaFlags:   []string{"flag"},
	}).Load(context.Background(), map[string]*objects.Value{
		"extraHeader": nil,
		"betaFlags":   nil,
	})
	if err != nil {
		t.Fatalf("nil header input: %v", err)
	}
	anthropic = mustLLM(t, resource).(llms.Anthropic)
	if anthropic.ExtraHeader["X-Trace"] != "1" || len(anthropic.BetaFlags) != 1 || anthropic.BetaFlags[0] != "flag" {
		t.Fatalf("nil header input: %#v %#v", anthropic.ExtraHeader, anthropic.BetaFlags)
	}
	resource, _, err = (LLM{
		Provider:    LLMProviderOpenAI,
		Addr:        "https://openai.example",
		ExtraHeader: map[string]string{"X-Trace": "1"},
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("openai header: %v", err)
	}
	if mustLLM(t, resource).(llms.OpenAI).ExtraHeader["X-Trace"] != "1" {
		t.Fatalf("openai header: %#v", resource)
	}
}

func TestLLMSpareWithoutSpiritIsLoadError(t *testing.T) {
	spare := func(map[string]any) spec.LLMGetter {
		t.Fatal("Spare was called")
		return nil
	}
	_, _, err := (LLM{Spare: spare}).Load(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "spec.LLMGetter") {
		t.Fatalf("spare without spirit: %v", err)
	}
	resource, _, err := (LLM{
		Provider: LLMProviderOpenAI,
		Addr:     "https://openai.example",
		Spare:    spare,
	}).Load(context.Background(), map[string]*objects.Value{"provider": nil})
	if err != nil {
		t.Fatalf("nil provider: %v", err)
	}
	if mustLLM(t, resource).(llms.OpenAI).Addr != "https://openai.example" {
		t.Fatalf("nil provider: %#v", resource)
	}
	_, _, err = (LLM{Spare: spare}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue("   "),
	})
	if err == nil || !strings.Contains(err.Error(), "spec.LLMGetter") {
		t.Fatalf("blank provider: %v", err)
	}
}

func TestLLMProviderWinsOverSpare(t *testing.T) {
	spare := func(map[string]any) spec.LLMGetter {
		t.Fatal("Spare was called")
		return nil
	}
	_, _, err := (LLM{Spare: spare}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue("nope"),
		"addr":     objects.NewValue("https://example"),
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported LLM provider") {
		t.Fatalf("input provider: %v", err)
	}
	resource, _, err := (LLM{
		Provider: LLMProviderOpenAI,
		Addr:     "https://openai.example",
		Spare:    spare,
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("field provider: %v", err)
	}
	if _, ok := mustLLM(t, resource).(llms.OpenAI); !ok {
		t.Fatalf("field provider: %#v", resource)
	}
	_, _, err = (LLM{Spare: spare}).Load(context.Background(), map[string]*objects.Value{
		"provider": objects.NewValue(1),
	})
	if err == nil {
		t.Fatal("wrong provider type used Spare")
	}
}

func TestLLMKeptFuncRunsEachCall(t *testing.T) {
	var spareCalls int
	var calls int
	compiled, err := (&graph.Builder{}).
		AddResource("llm", LLM{Spare: func(slot map[string]any) spec.LLMGetter {
			spareCalls++
			model, _ := slot["model"].(spec.LLMGetter)
			return model
		}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"llmKey": "llmKey"},
		}}).
		AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			resource, err := sp.GetResource(ctx, objects.ValueTo[string](input["llmKey"]))
			if err != nil {
				return nil, err
			}
			lookup := resource.(spec.LLMGetter)
			first := lookup().(*slotModel).content
			second := lookup().(*slotModel).content
			return map[string]*objects.Value{"value": objects.NewValue(first + "," + second)}, nil
		}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build spare graph: %v", err)
	}
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Slot: map[string]any{"model": spec.LLMGetter(func() spec.LLM {
		calls++
		if calls == 1 {
			return &slotModel{content: "first"}
		}
		return &slotModel{content: "second"}
	})}}).Range(func(event graph.Event) {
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
		t.Fatalf("kept func: %s", errorMessage)
	}
	if spareCalls != 1 || objects.ValueTo[string](output["value"]) != "first,second" {
		t.Fatalf("spareCalls=%d value=%q", spareCalls, objects.ValueTo[string](output["value"]))
	}
}

func TestLLMSpareReadsCurrentSlot(t *testing.T) {
	seen := ""
	first := &slotModel{content: "from-slot", seen: &seen}
	messages := []spec.Message{{
		Id: "user", Role: spec.RoleUser,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
	}}
	cover := "cover"
	compiled, err := (&graph.Builder{}).
		AddResource("llm", LLM{Spare: func(slot map[string]any) spec.LLMGetter {
			model, _ := slot["model"].(spec.LLMGetter)
			return model
		}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"llmKey": "llmKey"},
		}}).
		AddActor("caller", LLMCaller{Messages: messages, Model: &cover}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build spare graph: %v", err)
	}
	firstLookup := spec.LLMGetter(func() spec.LLM { return first })
	message, errorMessage := launchLLM(t, compiled, nil, map[string]any{"model": firstLookup})
	if errorMessage != "" {
		t.Fatalf("slot model: %s", errorMessage)
	}
	if len(message.Parts) != 1 || message.Parts[0].Content != "from-slot" {
		t.Fatalf("slot model: %#v", message)
	}
	if seen != "cover" || first.model != "" {
		t.Fatalf("overlay seen=%q model=%q", seen, first.model)
	}
	later := &slotModel{content: "later"}
	laterLookup := spec.LLMGetter(func() spec.LLM { return later })
	message, errorMessage = launchLLM(t, compiled, nil, map[string]any{"model": laterLookup})
	if errorMessage != "" {
		t.Fatalf("later slot model: %s", errorMessage)
	}
	if len(message.Parts) != 1 || message.Parts[0].Content != "later" {
		t.Fatalf("later slot model: %#v", message)
	}
	_, errorMessage = launchLLM(t, compiled, nil, map[string]any{"model": "nope"})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.LLMGetter") {
		t.Fatalf("wrong slot type: %q", errorMessage)
	}
	_, errorMessage = launchLLM(t, compiled, nil, map[string]any{})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.LLMGetter") {
		t.Fatalf("missing slot entry: %q", errorMessage)
	}
	_, errorMessage = launchLLM(t, compiled, nil, map[string]any{"model": spec.LLMGetter(func() spec.LLM { return nil })})
	if errorMessage == "" || !strings.Contains(errorMessage, "returned nil") {
		t.Fatalf("nil model: %q", errorMessage)
	}
}

func launchLLM(t *testing.T, compiled *graph.Graph, input map[string]*objects.Value, slot map[string]any) (spec.Message, string) {
	t.Helper()
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Input: input, Slot: slot}).Range(func(event graph.Event) {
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
		return spec.Message{}, errorMessage
	}
	return objects.ValueTo[spec.Message](output[messageKey]), ""
}

type slotModel struct {
	content string
	model   string
	seen    *string
}

func (llm slotModel) Call(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	if llm.seen != nil {
		*llm.seen = llm.model
	}
	return spec.Message{
		Id: "reply", Role: spec.RoleAssistant,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: llm.content}},
	}, spec.Usage{}, nil, nil
}

func (llm slotModel) WithTools([]spec.ToolDef) spec.LLM    { return llm }
func (llm slotModel) WithPrompt(string) spec.LLM           { return llm }
func (llm slotModel) WithModel(model string) spec.LLM      { llm.model = model; return llm }
func (llm slotModel) WithStream(bool) spec.LLM             { return llm }
func (llm slotModel) WithFormat(jsonschema.Value) spec.LLM { return llm }
func (llm slotModel) WithMaxTokens(*int) spec.LLM          { return llm }
func (llm slotModel) WithTopP(*float64) spec.LLM           { return llm }
func (llm slotModel) WithTemperature(*float64) spec.LLM    { return llm }
func (llm slotModel) WithThinking(string) spec.LLM         { return llm }
func (llm slotModel) Tools() []spec.ToolDef                { return nil }
func (llm slotModel) Prompt() string                       { return "" }
func (llm slotModel) Model() string                        { return llm.model }
func (llm slotModel) Stream() bool                         { return false }
func (llm slotModel) Format() jsonschema.Value             { return nil }
func (llm slotModel) MaxTokens() *int                      { return nil }
func (llm slotModel) TopP() *float64                       { return nil }
func (llm slotModel) Temperature() *float64                { return nil }
func (llm slotModel) Thinking() string                     { return "" }
