package ir_test

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/ir"
)

func TestBuiltinCatalogLoadsCurrentDefinitions(t *testing.T) {
	catalog := ir.NewBuiltin().Catalog()
	for _, id := range []string{"Pass", "Const", "Add", "Subtract", "NumberGreaterThan", "StringLength", "ArrayLength", "ObjectLength", "And", "Equal", "StringContains", "RequireString", "RequireNumber", "RequireBoolean", "RequireObject", "RequireArray", "RequireStringArray", "RequireNumberArray", "RequireBooleanArray", "RequireObjectArray", "RequireNullArray", "RequireNull", "GetOneShared", "GetShared", "DeleteShared", "SetFrameName", "SetFrameDes", "SetFrameMark", "HTTPRequest", "Script", "Bash", "FileRead", "FileWrite", "FileEdit", "MailFromObject", "ObjectFromMail", "MailsFromObjects", "ObjectsFromMails", "ToolDefFromObject", "ToolDefsFromObjects", "MessageFromObject", "FieldsFromMessage", "MessageFromFields", "ObjectFromMessage", "MessagesFromObjects", "ObjectsFromMessages", "PartFromObject", "PartsFromObjects", "ObjectFromPart", "ObjectsFromParts", "PartFromFields", "FieldsFromPart", "ToolCallFromObject", "ToolCallsFromObjects", "ObjectFromToolCall", "ObjectsFromToolCalls", "ToolCallFromFields", "FieldsFromToolCall", "TavilySearchToolDef", "TavilySearch", "ReadFileToolDef", "ReadFile", "WriteFileToolDef", "WriteFile", "EditFileToolDef", "EditFile", "LocalBashToolDef", "LocalBash", "SkillToolDef", "Skill", "SkillCatalog", "AskUserQuestionsToolDef", "WebFetchToolDef", "SpawnAgentToolDef", "LLMCaller", "ToolResultsCollector", "JevQuestionFromFields", "JevQuestionFromObject", "ObjectFromJevQuestion", "FieldsFromJevQuestion", "JevAnswerFromFields", "JevAnswerFromObject", "ObjectFromJevAnswer", "FieldsFromJevAnswer", "JevAssetFromFields", "JevAssetFromObject", "ObjectFromJevAsset", "FieldsFromJevAsset", "JevQuestionsFromQuestion", "JevQuestionFromQuestions", "JevQuestionsFromObject", "ObjectFromJevQuestions", "JevAnswersFromAnswer", "JevAnswerFromAnswers", "JevAnswersFromObject", "ObjectFromJevAnswers", "JevAssetsFromAsset", "JevAssetFromAssets", "JevAssetsFromObject", "ObjectFromJevAssets", "Jev", "PathAbs"} {
		definition, exists := catalog.Actors[id]
		if !exists {
			t.Fatalf("missing actor definition: %s", id)
		}
		if definition.Id != id || definition.ConfigSchema == nil {
			t.Fatalf("invalid actor definition %s: %#v", id, definition)
		}
	}
	for _, id := range []string{"BoolRouter", "SwitchRouter", "RoutesRouter", "MessagePartsRouter", "ToolValve", "ToolRouter"} {
		definition, exists := catalog.Routers[id]
		if !exists {
			t.Fatalf("missing router definition: %s", id)
		}
		if definition.Id != id || definition.ConfigSchema == nil {
			t.Fatalf("invalid router definition %s: %#v", id, definition)
		}
	}
	for _, id := range []string{"LLM", "Tools", "ToolDefs"} {
		definition, exists := catalog.Resources[id]
		if !exists || definition.Id != id || definition.ConfigSchema == nil {
			t.Fatalf("missing resource definition %s: %#v", id, definition)
		}
	}
	if len(catalog.Graphs) != 0 || len(catalog.Components) != 0 {
		t.Fatalf("unexpected unregistered builtin definitions: graphs=%#v components=%#v", catalog.Graphs, catalog.Components)
	}
}

func TestBuiltinCompilerBuildsLLMResource(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "llm",
		Exit:  "llm",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"provider": requiredField(ir.TypeString),
				"addr":     requiredField(ir.TypeString),
			},
			Outputs: map[string]ir.FieldDefinition{
				"llmKey": requiredField(ir.TypeString),
			},
		},
		Nodes: []ir.NodeSpec{{
			Name:     "llm",
			Resource: &ir.ResourceSpec{Id: "LLM"},
		}},
	})
	if err != nil {
		t.Fatalf("compile LLM resource: %v", err)
	}
	var key string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"provider": objects.NewValue("openai"),
		"addr":     objects.NewValue("https://openai.example"),
	}}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			key = objects.ValueTo[string](output["llmKey"])
		}
	})
	if key != "llm" {
		t.Fatalf("unexpected LLM resource key: %q", key)
	}
}

func TestBuiltinCompilerBuildsActor(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "pass",
		Exit:  "pass",
		Nodes: []ir.NodeSpec{{Name: "pass", Actor: &ir.ActorSpec{Id: "Pass"}}},
	})
	if err != nil {
		t.Fatalf("compile builtin actor: %v", err)
	}
	var status string
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("builtin actor status: %q", status)
	}
}

func TestBuiltinCompilerBuildsSetFrameName(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "boot",
		Exit:  "boot",
		AsyncBook: map[string][]string{
			"boot": {"worker"},
		},
		Nodes: []ir.NodeSpec{{
			Name:    "boot",
			Actor:   &ir.ActorSpec{Id: "Pass"},
			Options: &ir.NodeOptionsSpec{Next: []string{"worker"}},
		}, {
			Name:    "worker",
			Actor:   &ir.ActorSpec{Id: "Pass"},
			Options: &ir.NodeOptionsSpec{Dock: true, Next: []string{"name"}},
		}, {
			Name:  "name",
			Actor: &ir.ActorSpec{Id: "SetFrameName", Config: map[string]any{"name": "named"}},
		}},
	})
	if err != nil {
		t.Fatalf("compile SetFrameName: %v", err)
	}
	run := compiled.Launch(graph.Config{})
	var status string
	_ = run.Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	var child string
	for _, frame := range frames {
		if frame.Id == graph.MainFrameId {
			if frame.Name != graph.MainFrameName {
				t.Fatalf("main frame name = %q", frame.Name)
			}
			continue
		}
		child = frame.Name
	}
	if status != graph.RuntimeStatusCompleted || child != "named" {
		t.Fatalf("status=%q child=%q frames=%#v", status, child, frames)
	}
}

func TestBuiltinCompilerUsesToolCallerConfigToolCall(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{{
			Name: "caller",
			Actor: &ir.ActorSpec{Id: "ToolCaller", Config: map[string]any{
				"toolCall": map[string]any{"Id": "call-default", "Name": "lookup", "Arguments": `{"query":"weather"}`},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("compile ToolCaller: %v", err)
	}
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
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
		t.Fatalf("default tool call: %s", errorMessage)
	}
	parts := objects.ValueTo[[]spec.Part](output["parts"])
	if len(parts) != 1 || parts[0].Content != "err : tool not found" || parts[0].ToolCall.Id != "call-default" {
		t.Fatalf("default tool call: %#v", parts)
	}

	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{{
			Name:  "caller",
			Actor: &ir.ActorSpec{Id: "ToolCaller", Config: map[string]any{"toolKey": "tools"}},
		}},
	})
	if err != nil {
		t.Fatalf("compile toolKey: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{{Name: "caller", Actor: &ir.ActorSpec{Id: "ToolCaller"}}},
	})
	if err != nil {
		t.Fatalf("compile without toolKey: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{{
			Name:  "caller",
			Actor: &ir.ActorSpec{Id: "ToolCaller", Config: map[string]any{"toolsSlot": "tools"}},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("toolsSlot: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{{
			Name:  "caller",
			Actor: &ir.ActorSpec{Id: "ToolCaller", Config: map[string]any{"extra": true}},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "toolCall") {
		t.Fatalf("unknown config: %v", err)
	}
}

func TestBuiltinCompilerUsesToolsSlot(t *testing.T) {
	part := ir.TypeDefinition{Type: "ai.Part"}
	compileTools := func(config map[string]any) error {
		_, err := ir.NewBuiltin().Compile(ir.Spec{
			Entry: "caller",
			Exit:  "caller",
			Contract: ir.ContractDefinition{
				Inputs: map[string]ir.FieldDefinition{
					"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
				},
				Outputs: map[string]ir.FieldDefinition{
					"parts": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &part}, Required: true},
				},
			},
			Nodes: []ir.NodeSpec{
				{
					Name:     "tools",
					Resource: &ir.ResourceSpec{Id: "Tools", Config: config},
					Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
						"caller": {"toolKey": "toolKey"},
					}},
				},
				{Name: "caller", Actor: &ir.ActorSpec{Id: "ToolCaller"}},
			},
		})
		return err
	}
	if err := compileTools(map[string]any{"toolsSlot": "tools"}); err != nil {
		t.Fatalf("compile Tools: %v", err)
	}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"toolCall": {TypeDefinition: ir.TypeDefinition{Type: "ai.ToolCall"}, Required: true},
			},
			Outputs: map[string]ir.FieldDefinition{
				"parts": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &part}, Required: true},
			},
		},
		Nodes: []ir.NodeSpec{
			{
				Name:     "tools",
				Resource: &ir.ResourceSpec{Id: "Tools", Config: map[string]any{"toolsSlot": "tools"}},
				Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
					"caller": {"toolKey": "toolKey"},
				}},
			},
			{Name: "caller", Actor: &ir.ActorSpec{Id: "ToolCaller"}},
		},
	})
	if err != nil {
		t.Fatalf("compile Tools launch: %v", err)
	}
	batch := map[string]spec.Tool{"lookup": slotTool{content: "from-slot"}}
	batchLookup := spec.ToolsGetter(func() map[string]spec.Tool { return batch })
	parts, errorMessage := launchSlotTool(t, compiled, spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}, map[string]any{"tools": batchLookup})
	if errorMessage != "" {
		t.Fatalf("slot tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "from-slot" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("slot tool: %#v", parts)
	}
	batch["lookup"] = slotTool{content: "later"}
	parts, errorMessage = launchSlotTool(t, compiled, spec.ToolCall{Id: "call-2", Name: "lookup", Arguments: `{}`}, map[string]any{"tools": batchLookup})
	if errorMessage != "" {
		t.Fatalf("later slot tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "later" {
		t.Fatalf("later slot tool: %#v", parts)
	}
	parts, errorMessage = launchSlotTool(t, compiled, spec.ToolCall{Id: "call-3", Name: "missing", Arguments: `{}`}, map[string]any{"tools": batchLookup})
	if errorMessage != "" {
		t.Fatalf("missing name: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "err : tool not found" {
		t.Fatalf("missing name: %#v", parts)
	}
	_, errorMessage = launchSlotTool(t, compiled, spec.ToolCall{Id: "call-4", Name: "lookup", Arguments: `{}`}, map[string]any{"tools": "nope"})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.ToolsGetter") {
		t.Fatalf("wrong slot type: %q", errorMessage)
	}
	if err := compileTools(nil); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("empty toolsSlot: %v", err)
	}
	if err := compileTools(map[string]any{"toolsSlot": ""}); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("blank toolsSlot: %v", err)
	}
	if err := compileTools(map[string]any{"toolsSlot": "tools", "extra": true}); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("unknown config: %v", err)
	}
}

func TestBuiltinCompilerBuildsToolDefsResource(t *testing.T) {
	compileToolDefs := func(config map[string]any) error {
		_, err := ir.NewBuiltin().Compile(ir.Spec{
			Entry: "defs",
			Exit:  "defs",
			Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
				"toolDefsKey": requiredField(ir.TypeString),
			}},
			Nodes: []ir.NodeSpec{{
				Name:     "defs",
				Resource: &ir.ResourceSpec{Id: "ToolDefs", Config: config},
			}},
		})
		return err
	}
	if err := compileToolDefs(map[string]any{"toolsSlot": "tools"}); err != nil {
		t.Fatalf("compile ToolDefs: %v", err)
	}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "defs",
		Exit:  "defs",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"toolDefsKey": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{{
			Name:     "defs",
			Resource: &ir.ResourceSpec{Id: "ToolDefs", Config: map[string]any{"toolsSlot": "tools"}},
		}},
	})
	if err != nil {
		t.Fatalf("compile ToolDefs launch: %v", err)
	}
	var key string
	var errorMessage string
	_ = compiled.Launch(graph.Config{Slot: map[string]any{
		"tools": spec.ToolsGetter(func() map[string]spec.Tool { return nil }),
	}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			key = objects.ValueTo[string](output["toolDefsKey"])
		case graph.NodeErrEvent:
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				errorMessage = objects.ValueTo[string](failure["message"])
			}
		}
	})
	if errorMessage != "" {
		t.Fatalf("ToolDefs resource: %s", errorMessage)
	}
	if key != "defs" {
		t.Fatalf("unexpected ToolDefs resource key: %q", key)
	}
	if err := compileToolDefs(nil); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("empty toolsSlot: %v", err)
	}
	if err := compileToolDefs(map[string]any{"toolsSlot": ""}); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("blank toolsSlot: %v", err)
	}
	if err := compileToolDefs(map[string]any{"toolsSlot": "tools", "extra": true}); err == nil || !strings.Contains(err.Error(), "toolsSlot") {
		t.Fatalf("unknown config: %v", err)
	}
}

func TestBuiltinCompilerUsesLLMSlot(t *testing.T) {
	messageType := ir.TypeDefinition{Type: "ai.Message"}
	compileLLM := func(config map[string]any) error {
		_, err := ir.NewBuiltin().Compile(ir.Spec{
			Entry: "caller",
			Exit:  "caller",
			Contract: ir.ContractDefinition{
				Inputs: map[string]ir.FieldDefinition{
					"messages": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &messageType}, Required: true},
				},
				Outputs: map[string]ir.FieldDefinition{
					"message": {TypeDefinition: messageType, Required: true},
				},
			},
			Nodes: []ir.NodeSpec{
				{
					Name:     "llm",
					Resource: &ir.ResourceSpec{Id: "LLM", Config: config},
					Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
						"caller": {"llmKey": "llmKey"},
					}},
				},
				{Name: "caller", Actor: &ir.ActorSpec{Id: "LLMCaller", Config: map[string]any{"model": "cover"}}},
			},
		})
		return err
	}
	if err := compileLLM(map[string]any{"llmSlot": "model"}); err != nil {
		t.Fatalf("compile LLM slot: %v", err)
	}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"messages": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &messageType}, Required: true},
			},
			Outputs: map[string]ir.FieldDefinition{
				"message": {TypeDefinition: messageType, Required: true},
			},
		},
		Nodes: []ir.NodeSpec{
			{
				Name:     "llm",
				Resource: &ir.ResourceSpec{Id: "LLM", Config: map[string]any{"llmSlot": "model"}},
				Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
					"caller": {"llmKey": "llmKey"},
				}},
			},
			{Name: "caller", Actor: &ir.ActorSpec{Id: "LLMCaller", Config: map[string]any{"model": "cover"}}},
		},
	})
	if err != nil {
		t.Fatalf("compile LLM slot launch: %v", err)
	}
	model := &irSlotLLM{content: "from-slot"}
	modelLookup := spec.LLMGetter(func() spec.LLM { return model })
	messages := []spec.Message{{
		Id: "user", Role: spec.RoleUser,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: "hello"}},
	}}
	message, errorMessage := launchSlotLLM(t, compiled, messages, map[string]any{"model": modelLookup})
	if errorMessage != "" {
		t.Fatalf("slot model: %s", errorMessage)
	}
	if len(message.Parts) != 1 || message.Parts[0].Content != "from-slot:cover" {
		t.Fatalf("slot model: %#v", message)
	}
	if model.model != "" {
		t.Fatalf("overlay wrote back: %q", model.model)
	}
	model.content = "later"
	message, errorMessage = launchSlotLLM(t, compiled, messages, map[string]any{"model": modelLookup})
	if errorMessage != "" {
		t.Fatalf("later slot model: %s", errorMessage)
	}
	if len(message.Parts) != 1 || message.Parts[0].Content != "later:cover" {
		t.Fatalf("later slot model: %#v", message)
	}
	_, errorMessage = launchSlotLLM(t, compiled, messages, map[string]any{"model": "nope"})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.LLMGetter") {
		t.Fatalf("wrong slot type: %q", errorMessage)
	}
	if err := compileLLM(map[string]any{"llmSlot": ""}); err == nil || !strings.Contains(err.Error(), "llmSlot") {
		t.Fatalf("blank llmSlot: %v", err)
	}
	providerCompiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"messages": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &messageType}, Required: true},
			},
			Outputs: map[string]ir.FieldDefinition{
				"message": {TypeDefinition: messageType, Required: true},
			},
		},
		Nodes: []ir.NodeSpec{
			{
				Name: "llm",
				Resource: &ir.ResourceSpec{Id: "LLM", Config: map[string]any{
					"llmSlot":  "model",
					"provider": "nope",
					"addr":     "https://example",
				}},
				Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
					"caller": {"llmKey": "llmKey"},
				}},
			},
			{Name: "caller", Actor: &ir.ActorSpec{Id: "LLMCaller", Config: map[string]any{"model": "cover"}}},
		},
	})
	if err != nil {
		t.Fatalf("compile provider over slot: %v", err)
	}
	_, errorMessage = launchSlotLLM(t, providerCompiled, messages, map[string]any{"model": model})
	if errorMessage == "" || !strings.Contains(errorMessage, "unsupported LLM provider") {
		t.Fatalf("provider did not win: %q", errorMessage)
	}
	if err := compileLLM(map[string]any{"nope": true}); err == nil || !strings.Contains(err.Error(), "unknown key") {
		t.Fatalf("unknown config: %v", err)
	}
	if _, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "caller",
		Exit:  "caller",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"messages": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &messageType}, Required: true},
			},
			Outputs: map[string]ir.FieldDefinition{
				"message": {TypeDefinition: messageType, Required: true},
			},
		},
		Nodes: []ir.NodeSpec{
			{
				Name:     "llm",
				Resource: &ir.ResourceSpec{Id: "LLM"},
				Options: &ir.NodeOptionsSpec{Keymaps: map[string]map[string]string{
					"caller": {"llmKey": "llmKey"},
				}},
			},
			{Name: "caller", Actor: &ir.ActorSpec{Id: "LLMCaller", Config: map[string]any{"toolDefsKey": "defs"}}},
		},
	}); err != nil {
		t.Fatalf("toolDefsKey config: %v", err)
	}
}

type irSlotLLM struct {
	content string
	model   string
}

func (llm irSlotLLM) Call(context.Context, []spec.Message, spec.StreamEmitter) (spec.Message, spec.Usage, map[string]any, error) {
	return spec.Message{
		Id: "reply", Role: spec.RoleAssistant,
		Parts: []spec.Part{{Type: spec.TextMessage, Status: spec.StatusCompleted, Content: llm.content + ":" + llm.model}},
	}, spec.Usage{}, nil, nil
}

func (llm irSlotLLM) WithTools([]spec.ToolDef) spec.LLM    { return llm }
func (llm irSlotLLM) WithPrompt(string) spec.LLM           { return llm }
func (llm irSlotLLM) WithModel(model string) spec.LLM      { llm.model = model; return llm }
func (llm irSlotLLM) WithStream(bool) spec.LLM             { return llm }
func (llm irSlotLLM) WithFormat(jsonschema.Value) spec.LLM { return llm }
func (llm irSlotLLM) WithMaxTokens(*int) spec.LLM          { return llm }
func (llm irSlotLLM) WithTopP(*float64) spec.LLM           { return llm }
func (llm irSlotLLM) WithTemperature(*float64) spec.LLM    { return llm }
func (llm irSlotLLM) Tools() []spec.ToolDef                { return nil }
func (llm irSlotLLM) Prompt() string                       { return "" }
func (llm irSlotLLM) Model() string                        { return llm.model }
func (llm irSlotLLM) Stream() bool                         { return false }
func (llm irSlotLLM) Format() jsonschema.Value             { return nil }
func (llm irSlotLLM) MaxTokens() *int                      { return nil }
func (llm irSlotLLM) TopP() *float64                       { return nil }
func (llm irSlotLLM) Temperature() *float64                { return nil }

func launchSlotLLM(t *testing.T, compiled *graph.Graph, messages []spec.Message, slot map[string]any) (spec.Message, string) {
	t.Helper()
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{
		Input: map[string]*objects.Value{"messages": objects.NewValue(messages)},
		Slot:  slot,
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
	if errorMessage != "" {
		return spec.Message{}, errorMessage
	}
	return objects.ValueTo[spec.Message](output["message"]), ""
}

type slotTool struct {
	content string
}

func (slotTool) Def() spec.ToolDef { return spec.ToolDef{} }

func (tool slotTool) Call(context.Context, string) []spec.Part {
	return []spec.Part{{Type: spec.TextMessage, Content: tool.content}}
}

func launchSlotTool(t *testing.T, compiled *graph.Graph, call spec.ToolCall, slot map[string]any) ([]spec.Part, string) {
	t.Helper()
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{
		Input: map[string]*objects.Value{"toolCall": objects.NewValue(call)},
		Slot:  slot,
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
	if errorMessage != "" {
		return nil, errorMessage
	}
	return objects.ValueTo[[]spec.Part](output["parts"]), ""
}

func TestBuiltinCompilerBuildsRouter(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeBoolean}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "BoolRouter", Branches: map[string][]ir.RouteSpec{
					"true": {{Target: "done"}}, "false": {{Target: "done"}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err != nil {
		t.Fatalf("compile builtin router: %v", err)
	}
	var status string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{"value": objects.NewValue(true)}}).Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("builtin router status: %q", status)
	}
}

func TestBuiltinCompilerRoutesLargeNumber(t *testing.T) {
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeNumber}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "number"},
					Branches: map[string][]ir.RouteSpec{
						"1000000": {{Target: "done", Payload: map[string]any{"mark": "hit"}}},
						"_":       {{Target: "done", Payload: map[string]any{"mark": "miss"}}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err != nil {
		t.Fatalf("compile large number switch: %v", err)
	}
	var status, mark string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{"value": objects.NewValue(float64(1000000))}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			mark = objects.ValueTo[string](output["mark"])
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted || mark != "hit" {
		t.Fatalf("status=%q mark=%q", status, mark)
	}
}

func TestBuiltinCompilerAcceptsToolRouterAsync(t *testing.T) {
	part := ir.TypeDefinition{Type: "ai.Part"}
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"parts": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &part}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "ToolRouter",
					Config: map[string]any{"async": []any{"search"}},
					Branches: map[string][]ir.RouteSpec{
						"_":        {{Target: "done"}},
						"receipt":  {{Target: "done"}},
						"register": {{Target: "done"}},
						"complete": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err != nil {
		t.Fatalf("compile ToolRouter async: %v", err)
	}
}

func TestBuiltinCompilerRequiresExplicitMessageConversion(t *testing.T) {
	compiler := ir.NewBuiltin()
	objectElement := ir.TypeDefinition{Type: ir.TypeObject}
	compiler.RegisterActor(ir.Definition{
		Id: "objectSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"llmKey":   requiredField(ir.TypeString),
			"messages": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &objectElement}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "llm",
		Nodes: []ir.NodeSpec{
			{
				Name:    "source",
				Actor:   &ir.ActorSpec{Id: "objectSource"},
				Options: &ir.NodeOptionsSpec{Next: []string{"llm"}},
			},
			{Name: "llm", Actor: &ir.ActorSpec{Id: "LLMCaller"}},
		},
	})
	if err == nil {
		t.Fatal("array<object> connected directly to LLMCaller")
	}
}

func TestBuiltinCompilerAcceptsExplicitMessageConversion(t *testing.T) {
	compiler := ir.NewBuiltin()
	objectElement := ir.TypeDefinition{Type: ir.TypeObject}
	compiler.RegisterActor(ir.Definition{
		Id: "objectSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"llmKey":  requiredField(ir.TypeString),
			"objects": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &objectElement}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "llm",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"message": {TypeDefinition: ir.TypeDefinition{Type: "ai.Message"}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "objectSource"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"convert"},
					Keymaps: map[string]map[string]string{"llm": {"llmKey": "llmKey"}},
				},
			},
			{
				Name:    "convert",
				Actor:   &ir.ActorSpec{Id: "MessagesFromObjects"},
				Options: &ir.NodeOptionsSpec{Next: []string{"llm"}},
			},
			{Name: "llm", Actor: &ir.ActorSpec{Id: "LLMCaller"}},
		},
	})
	if err != nil {
		t.Fatalf("explicit message conversion rejected: %v", err)
	}
}

func TestBuiltinCompilerConnectsJevTables(t *testing.T) {
	compiler := ir.NewBuiltin()
	compiler.RegisterActor(ir.Definition{
		Id: "ticket",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"object": requiredField(ir.TypeObject),
			"state":  requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	question := ir.TypeDefinition{Type: "jev.Question"}
	answer := ir.TypeDefinition{Type: "jev.Answer"}
	_, err := compiler.Compile(ir.Spec{
		Entry: "ticket",
		Exit:  "fields",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"choice":        {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString}},
			"score":         {TypeDefinition: ir.TypeDefinition{Type: ir.TypeNumber}},
			"confidence":    {TypeDefinition: ir.TypeDefinition{Type: ir.TypeNumber}},
			"probabilities": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeObject}},
			"legend":        {TypeDefinition: ir.TypeDefinition{Type: ir.TypeObject}},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "ticket",
				Actor: &ir.ActorSpec{Id: "ticket"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"build", "jev"},
					Keymaps: map[string]map[string]string{
						"build": {"object": "criteria"},
						"jev":   {"state": "state"},
					},
				},
			},
			{
				Name:  "build",
				Actor: &ir.ActorSpec{Id: "JevQuestionFromFields", Config: map[string]any{"type": "choice"}},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"merge"},
					Keymaps: map[string]map[string]string{"merge": {"question": "department"}},
				},
			},
			{
				Name:  "merge",
				Actor: &ir.ActorSpec{Id: "JevQuestionsFromQuestion"},
				Contract: &ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
					"department": {TypeDefinition: question, Required: true},
				}},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"jev"},
					Keymaps: map[string]map[string]string{"jev": {"questions": "questions"}},
				},
			},
			{
				Name:  "jev",
				Actor: &ir.ActorSpec{Id: "Jev"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"split"},
					Keymaps: map[string]map[string]string{"split": {"answers": "answers"}},
				},
			},
			{
				Name:  "split",
				Actor: &ir.ActorSpec{Id: "JevAnswerFromAnswers"},
				Contract: &ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
					"department": {TypeDefinition: answer, Required: true},
				}},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"fields"},
					Keymaps: map[string]map[string]string{"fields": {"department": "answer"}},
				},
			},
			{Name: "fields", Actor: &ir.ActorSpec{Id: "FieldsFromJevAnswer"}},
		},
	})
	if err != nil {
		t.Fatalf("jev table wiring: %v", err)
	}

	_, err = compiler.Compile(ir.Spec{
		Entry: "ticket",
		Exit:  "jev",
		Nodes: []ir.NodeSpec{
			{
				Name:  "ticket",
				Actor: &ir.ActorSpec{Id: "ticket"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"jev"},
					Keymaps: map[string]map[string]string{"jev": {"object": "questions"}},
				},
			},
			{Name: "jev", Actor: &ir.ActorSpec{Id: "Jev"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "object -> jev.Questions") {
		t.Fatalf("plain object accepted as questions: %v", err)
	}

	_, err = compiler.Compile(ir.Spec{
		Entry: "ticket",
		Exit:  "jev",
		Nodes: []ir.NodeSpec{
			{
				Name:  "ticket",
				Actor: &ir.ActorSpec{Id: "ticket"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"questions", "jev"},
					Keymaps: map[string]map[string]string{
						"questions": {"object": "object"},
						"jev":       {"state": "state"},
					},
				},
			},
			{
				Name:  "questions",
				Actor: &ir.ActorSpec{Id: "JevQuestionsFromObject"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"jev"},
					Keymaps: map[string]map[string]string{"jev": {"questions": "questions"}},
				},
			},
			{Name: "jev", Actor: &ir.ActorSpec{Id: "Jev"}},
		},
	})
	if err != nil {
		t.Fatalf("object table into jev: %v", err)
	}
}

func TestBuiltinCompilerRequiresExplicitMailConversion(t *testing.T) {
	compiler := ir.NewBuiltin()
	objectElement := ir.TypeDefinition{Type: ir.TypeObject}
	compiler.RegisterActor(ir.Definition{
		Id: "mailSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"frameId": requiredField(ir.TypeString),
			"mails":   {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &objectElement}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "post",
		Nodes: []ir.NodeSpec{
			{Name: "source", Actor: &ir.ActorSpec{Id: "mailSource"}, Options: &ir.NodeOptionsSpec{Next: []string{"post"}}},
			{Name: "post", Actor: &ir.ActorSpec{Id: "PostMail"}},
		},
	})
	if err == nil {
		t.Fatal("array<object> connected directly to PostMail")
	}
}

func TestBuiltinCompilerAcceptsExplicitMailConversion(t *testing.T) {
	compiler := ir.NewBuiltin()
	objectElement := ir.TypeDefinition{Type: ir.TypeObject}
	compiler.RegisterActor(ir.Definition{
		Id: "mailSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"frameId": requiredField(ir.TypeString),
			"objects": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &objectElement}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "post",
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "mailSource"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"convert"},
					Keymaps: map[string]map[string]string{"post": {"frameId": "frameId"}},
				},
			},
			{Name: "convert", Actor: &ir.ActorSpec{Id: "MailsFromObjects"}, Options: &ir.NodeOptionsSpec{Next: []string{"post"}}},
			{Name: "post", Actor: &ir.ActorSpec{Id: "PostMail"}},
		},
	})
	if err != nil {
		t.Fatalf("explicit mail conversion rejected: %v", err)
	}
}

func TestBuiltinDynamicContracts(t *testing.T) {
	compiler := ir.NewBuiltin()
	for _, test := range []struct {
		name     string
		actorId  string
		contract ir.ContractDefinition
		config   map[string]any
		wantErr  bool
	}{
		{name: "ValueOr custom input", actorId: "ValueOr", contract: ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{"T": {Type: ir.TypeString}}, Inputs: map[string]ir.FieldDefinition{"first": requiredField(ir.TypeString)}}},
		{name: "ArrayFrom custom input", actorId: "ArrayFrom", contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{"first": requiredField(ir.TypeString)}}},
		{name: "Suspend custom fields", actorId: "Suspend", contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"reason": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"answer": requiredField(ir.TypeString)},
		}},
		{name: "Const cannot add output", actorId: "Const", config: map[string]any{"value": "const"}, contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{"extra": requiredField(ir.TypeString)}}, wantErr: true},
		{name: "Script custom fields", actorId: "Script", config: map[string]any{"language": "python", "source": "pass"}, contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"value": requiredField(ir.TypeNumber)},
			Outputs: map[string]ir.FieldDefinition{"result": requiredField(ir.TypeNumber)},
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := compiler.Compile(ir.Spec{
				Entry: "node",
				Exit:  "node",
				Contract: ir.ContractDefinition{
					Inputs:  test.contract.Inputs,
					Outputs: test.contract.Outputs,
				},
				Nodes: []ir.NodeSpec{{
					Name: "node", Actor: &ir.ActorSpec{Id: test.actorId, Config: test.config}, Contract: &test.contract,
				}},
			})
			if (err != nil) != test.wantErr {
				t.Fatalf("unexpected compile error: %v", err)
			}
		})
	}
}

func TestBuiltinGenericContracts(t *testing.T) {
	compiler := ir.NewBuiltin()
	stringArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &ir.TypeDefinition{Type: ir.TypeString}}
	compiler.RegisterActor(ir.Definition{
		Id: "genericSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"condition": requiredField(ir.TypeBoolean),
			"name":      requiredField(ir.TypeString),
			"fallback":  requiredField(ir.TypeString),
			"names":     {TypeDefinition: stringArray, Required: true},
			"index":     requiredField(ir.TypeNumber),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "select",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "genericSource"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"select"},
					Keymaps: map[string]map[string]string{"select": {
						"name":      "whenTrue",
						"fallback":  "whenFalse",
						"condition": "condition",
					}},
				},
			},
			{Name: "select", Actor: &ir.ActorSpec{Id: "Select"}, Contract: &ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{"T": {Type: ir.TypeString}}}},
		},
	})
	if err != nil {
		t.Fatalf("generic Select contract rejected: %v", err)
	}
	_, err = compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "item",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "genericSource"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"item"},
					Keymaps: map[string]map[string]string{"item": {"names": "array", "index": "index"}},
				},
			},
			{Name: "item", Actor: &ir.ActorSpec{Id: "ArrayGetItem"}, Contract: &ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{"T": {Type: ir.TypeString}}}},
		},
	})
	if err != nil {
		t.Fatalf("generic ArrayGetItem contract rejected: %v", err)
	}
}

func TestBuiltinArrayGenericContracts(t *testing.T) {
	compiler := ir.NewBuiltin()
	arrayOf := func(element ir.TypeDefinition) ir.TypeDefinition {
		return ir.TypeDefinition{Type: ir.TypeArray, Element: &element}
	}
	stringType := ir.TypeDefinition{Type: ir.TypeString}
	numberType := ir.TypeDefinition{Type: ir.TypeNumber}
	stringArray := arrayOf(stringType)
	numberArray := arrayOf(numberType)
	compiler.RegisterActor(ir.Definition{
		Id: "arrayGenericSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"names":      {TypeDefinition: stringArray, Required: true},
			"otherNames": {TypeDefinition: stringArray, Required: true},
			"index":      requiredField(ir.TypeNumber),
			"start":      requiredField(ir.TypeNumber),
			"end":        requiredField(ir.TypeNumber),
			"value":      requiredField(ir.TypeString),
			"initial":    requiredField(ir.TypeNumber),
			"where":      requiredField(ir.TypeObject),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "stringToNumberMapper",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"item":  {TypeDefinition: stringType, Required: true},
				"index": requiredField(ir.TypeNumber),
			},
			Outputs: map[string]ir.FieldDefinition{"result": requiredField(ir.TypeNumber)},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "stringPredicate",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"item":  {TypeDefinition: stringType, Required: true},
				"index": requiredField(ir.TypeNumber),
			},
			Outputs: map[string]ir.FieldDefinition{"result": requiredField(ir.TypeBoolean)},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "numberReducer",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"state": requiredField(ir.TypeNumber),
				"item":  {TypeDefinition: stringType, Required: true},
				"index": requiredField(ir.TypeNumber),
			},
			Outputs: map[string]ir.FieldDefinition{"result": requiredField(ir.TypeNumber)},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	tests := []struct {
		name     string
		actorId  string
		config   map[string]any
		typeArgs map[string]ir.TypeDefinition
		keymaps  map[string]string
		outputs  map[string]ir.FieldDefinition
	}{
		{
			name:     "set item",
			actorId:  "ArraySetItem",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "index": "index", "value": "value"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "delete item",
			actorId:  "ArrayDeleteItem",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "index": "index"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "append item",
			actorId:  "ArrayAppendItem",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "value": "value"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "concat",
			actorId:  "ArrayConcat",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "left", "otherNames": "right"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "difference",
			actorId:  "ArrayDifference",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "otherNames": "other"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "intersection",
			actorId:  "ArrayIntersection",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "otherNames": "other"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "slice",
			actorId:  "ArraySlice",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "start": "start", "end": "end"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "split",
			actorId:  "ArraySplit",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "index": "index"},
			outputs: map[string]ir.FieldDefinition{
				"left":  {TypeDefinition: stringArray, Required: true},
				"right": {TypeDefinition: stringArray, Required: true},
			},
		},
		{
			name:     "reverse",
			actorId:  "ArrayReverse",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "map",
			actorId:  "ArrayMap",
			config:   map[string]any{"mapper": "mapper"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType, "U": numberType},
			keymaps:  map[string]string{"names": "array"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: numberArray, Required: true}},
		},
		{
			name:     "filter",
			actorId:  "ArrayFilter",
			config:   map[string]any{"predicate": "predicate"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "find",
			actorId:  "ArrayFind",
			config:   map[string]any{"predicate": "predicate"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array"},
			outputs: map[string]ir.FieldDefinition{
				"result": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString, Nullable: true}, Required: true},
				"index":  requiredField(ir.TypeNumber),
				"found":  requiredField(ir.TypeBoolean),
			},
		},
		{
			name:     "some",
			actorId:  "ArraySome",
			config:   map[string]any{"predicate": "predicate"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array"},
			outputs:  map[string]ir.FieldDefinition{"result": requiredField(ir.TypeBoolean)},
		},
		{
			name:     "every",
			actorId:  "ArrayEvery",
			config:   map[string]any{"predicate": "predicate"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array"},
			outputs:  map[string]ir.FieldDefinition{"result": requiredField(ir.TypeBoolean)},
		},
		{
			name:     "reduce",
			actorId:  "ArrayReduce",
			config:   map[string]any{"reducer": "reducer"},
			typeArgs: map[string]ir.TypeDefinition{"T": stringType, "S": numberType},
			keymaps:  map[string]string{"names": "array", "initial": "initial"},
			outputs:  map[string]ir.FieldDefinition{"result": requiredField(ir.TypeNumber)},
		},
		{
			name:     "filter where",
			actorId:  "ArrayFilterWhere",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "where": "where"},
			outputs:  map[string]ir.FieldDefinition{"result": {TypeDefinition: stringArray, Required: true}},
		},
		{
			name:     "find where",
			actorId:  "ArrayFindWhere",
			typeArgs: map[string]ir.TypeDefinition{"T": stringType},
			keymaps:  map[string]string{"names": "array", "where": "where"},
			outputs: map[string]ir.FieldDefinition{
				"result": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString, Nullable: true}, Required: true},
				"index":  requiredField(ir.TypeNumber),
				"found":  requiredField(ir.TypeBoolean),
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := compiler.Compile(ir.Spec{
				Entry:    "source",
				Exit:     "array",
				Contract: ir.ContractDefinition{Outputs: test.outputs},
				Nodes: []ir.NodeSpec{
					{
						Name:  "source",
						Actor: &ir.ActorSpec{Id: "arrayGenericSource"},
						Options: &ir.NodeOptionsSpec{
							Next:    []string{"array"},
							Keymaps: map[string]map[string]string{"array": test.keymaps},
						},
					},
					{Name: "mapper", Actor: &ir.ActorSpec{Id: "stringToNumberMapper"}},
					{Name: "predicate", Actor: &ir.ActorSpec{Id: "stringPredicate"}},
					{Name: "reducer", Actor: &ir.ActorSpec{Id: "numberReducer"}},
					{Name: "array", Actor: &ir.ActorSpec{Id: test.actorId, Config: test.config}, Contract: &ir.ContractDefinition{TypeArgs: test.typeArgs}},
				},
			})
			if err != nil {
				t.Fatalf("generic %s contract rejected: %v", test.actorId, err)
			}
		})
	}
}

func TestBuiltinCompilerAllowsRequireNarrowing(t *testing.T) {
	compiler := ir.NewBuiltin()
	stringType := ir.TypeDefinition{Type: ir.TypeString}
	compiler.RegisterActor(ir.Definition{
		Id: "anySource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeAny),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "trim",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "anySource"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"require"},
				},
			},
			{
				Name:  "require",
				Actor: &ir.ActorSpec{Id: "RequireString"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"trim"},
					Keymaps: map[string]map[string]string{"trim": {"result": "value"}},
				},
			},
			{Name: "trim", Actor: &ir.ActorSpec{Id: "StringTrim"}},
		},
	})
	if err != nil {
		t.Fatalf("require string narrowing rejected: %v", err)
	}
	_, err = compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "require",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &ir.TypeDefinition{Type: ir.TypeAny}}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "anySource"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"require"},
				},
			},
			{Name: "require", Actor: &ir.ActorSpec{Id: "RequireArray"}},
		},
	})
	if err != nil {
		t.Fatalf("require array narrowing rejected: %v", err)
	}
	_, err = compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "require",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &stringType}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "anySource"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"require"},
				},
			},
			{Name: "require", Actor: &ir.ActorSpec{Id: "RequireStringArray"}},
		},
	})
	if err != nil {
		t.Fatalf("require string array narrowing rejected: %v", err)
	}
}

func TestBuiltinCompilerAllowsAnyOutputRefinement(t *testing.T) {
	compiler := ir.NewBuiltin()
	compiler.RegisterActor(ir.Definition{
		Id: "pathSource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeAny),
			"path":  requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "trim",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "pathSource"},
				Options: &ir.NodeOptionsSpec{
					Next: []string{"path"},
				},
			},
			{
				Name:  "path",
				Actor: &ir.ActorSpec{Id: "ValueGetPath"},
				Contract: &ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
					"result": requiredField(ir.TypeString),
				}},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"trim"},
					Keymaps: map[string]map[string]string{"trim": {"result": "value"}},
				},
			},
			{Name: "trim", Actor: &ir.ActorSpec{Id: "StringTrim"}},
		},
	})
	if err != nil {
		t.Fatalf("any output refinement rejected: %v", err)
	}
}

func TestBuiltinGenericContractsRejectInvalidTypeArgs(t *testing.T) {
	compiler := ir.NewBuiltin()
	_, err := compiler.Compile(ir.Spec{
		Entry: "value",
		Exit:  "value",
		Nodes: []ir.NodeSpec{{Name: "value", Actor: &ir.ActorSpec{Id: "ValueOr"}}},
	})
	if err == nil {
		t.Fatal("ValueOr without type argument accepted")
	}
	numberArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &ir.TypeDefinition{Type: ir.TypeNumber}}
	compiler.RegisterActor(ir.Definition{
		Id: "numberArraySource",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"numbers": {TypeDefinition: numberArray, Required: true},
			"index":   requiredField(ir.TypeNumber),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	_, err = compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "item",
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "numberArraySource"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"item"},
					Keymaps: map[string]map[string]string{"item": {"numbers": "array", "index": "index"}},
				},
			},
			{Name: "item", Actor: &ir.ActorSpec{Id: "ArrayGetItem"}, Contract: &ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{"T": {Type: ir.TypeString}}}},
		},
	})
	if err == nil {
		t.Fatal("ArrayGetItem accepted mismatched element type argument")
	}
}

func TestBuiltinCompilerRejectsUnknownID(t *testing.T) {
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "unknown",
		Exit:  "unknown",
		Nodes: []ir.NodeSpec{{Name: "unknown", Actor: &ir.ActorSpec{Id: "Unknown"}}},
	})
	if err == nil {
		t.Fatal("unknown builtin actor accepted")
	}
}

func TestBuiltinCompilerMergesCustomObjectFromInputs(t *testing.T) {
	compiler := ir.NewBuiltin()
	compiler.RegisterActor(ir.Definition{
		Id: "source",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"name": requiredField(ir.TypeString),
			"age":  requiredField(ir.TypeNumber),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{
				"name": objects.NewValue("limbo"),
				"age":  objects.NewValue(3),
			}, nil
		}), nil
	})
	compiled, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "object",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeObject),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:    "source",
				Actor:   &ir.ActorSpec{Id: "source"},
				Options: &ir.NodeOptionsSpec{Next: []string{"object"}},
			},
			{
				Name:  "object",
				Actor: &ir.ActorSpec{Id: "ObjectFrom"},
				Contract: &ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
					"name": requiredField(ir.TypeString),
					"age":  requiredField(ir.TypeNumber),
				}},
			},
		},
	})
	if err != nil {
		t.Fatalf("compile ObjectFrom custom inputs: %v", err)
	}
	var result map[string]any
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			result = objects.ValueTo[map[string]any](output["result"])
		}
	})
	if result["name"] != "limbo" || objects.ValueTo[int](objects.NewValue(result["age"])) != 3 {
		t.Fatalf("unexpected ObjectFrom result: %#v", result)
	}
}

func TestBuiltinCompilerRejectsCustomFieldsOnFixedContract(t *testing.T) {
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "uuid",
		Exit:  "uuid",
		Nodes: []ir.NodeSpec{{
			Name:  "uuid",
			Actor: &ir.ActorSpec{Id: "UUID"},
			Contract: &ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
				"extra": requiredField(ir.TypeString),
			}},
		}},
	})
	if err == nil {
		t.Fatal("custom output on fixed contract accepted")
	}
}

func TestBuiltinCompilerAcceptsOmissionConfig(t *testing.T) {
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "string", "value": "a"},
					Branches: map[string][]ir.RouteSpec{
						"a": {{Target: "done"}},
						"_": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err != nil {
		t.Fatalf("switch string value: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "number", "value": float64(0)},
					Branches: map[string][]ir.RouteSpec{
						"0": {{Target: "done"}},
						"_": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err != nil {
		t.Fatalf("switch number value: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "number", "value": "0"},
					Branches: map[string][]ir.RouteSpec{
						"_": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "number") {
		t.Fatalf("string value for number switch: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "string", "value": float64(0)},
					Branches: map[string][]ir.RouteSpec{
						"_": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "string") {
		t.Fatalf("number value for string switch: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "string", "extra": true},
					Branches: map[string][]ir.RouteSpec{
						"_": {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown key") {
		t.Fatalf("unknown switch config: %v", err)
	}

	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "llm",
		Exit:  "llm",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"provider": requiredField(ir.TypeString),
				"addr":     requiredField(ir.TypeString),
			},
			Outputs: map[string]ir.FieldDefinition{
				"llmKey": requiredField(ir.TypeString),
			},
		},
		Nodes: []ir.NodeSpec{{
			Name: "llm",
			Resource: &ir.ResourceSpec{Id: "LLM", Config: map[string]any{
				"extraHeader": map[string]any{},
				"betaFlags":   []any{},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("llm header config: %v", err)
	}

	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "jev",
		Exit:  "jev",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"state": requiredField(ir.TypeString),
			},
			Outputs: map[string]ir.FieldDefinition{
				"model":   requiredField(ir.TypeString),
				"usage":   requiredField(ir.TypeObject),
				"answers": {TypeDefinition: ir.TypeDefinition{Type: "jev.Answers"}, Required: true},
			},
		},
		Nodes: []ir.NodeSpec{{
			Name:  "jev",
			Actor: &ir.ActorSpec{Id: "Jev", Config: map[string]any{"state": ""}},
		}},
	})
	if err != nil {
		t.Fatalf("jev state config: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "jev",
		Exit:  "jev",
		Contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"state": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"model": requiredField(ir.TypeString), "usage": requiredField(ir.TypeObject)},
		},
		Nodes: []ir.NodeSpec{{
			Name: "jev",
			Actor: &ir.ActorSpec{Id: "Jev", Config: map[string]any{
				"state":       "",
				"longContext": true,
				"assets": map[string]any{
					"logo": map[string]any{"data_base64": "aGVsbG8=", "format": "png"},
				},
				"questions": map[string]any{
					"department": map[string]any{
						"type":     "choice",
						"criteria": map[string]any{"technical": "bugs"},
					},
				},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("jev questions config: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "jev",
		Exit:  "jev",
		Contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"state": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"model": requiredField(ir.TypeString), "usage": requiredField(ir.TypeObject)},
		},
		Nodes: []ir.NodeSpec{{
			Name: "jev",
			Actor: &ir.ActorSpec{Id: "Jev", Config: map[string]any{
				"questions": map[string]any{"department": map[string]any{"type": "other"}},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("jev question type: %v", err)
	}
	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "jev",
		Exit:  "jev",
		Contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"state": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"model": requiredField(ir.TypeString), "usage": requiredField(ir.TypeObject)},
		},
		Nodes: []ir.NodeSpec{{
			Name: "jev",
			Actor: &ir.ActorSpec{Id: "Jev", Config: map[string]any{
				"questions": map[string]any{"state": map[string]any{"type": "box", "instructions": "find"}},
			}},
		}},
	})
	if err != nil {
		t.Fatalf("jev question id state: %v", err)
	}
}

func TestBuiltinCompilerRejectsDuplicateNumericBranches(t *testing.T) {
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{
					Id:     "SwitchRouter",
					Config: map[string]any{"sourceValueType": "number"},
					Branches: map[string][]ir.RouteSpec{
						"1":   {{Target: "done"}},
						"1.0": {{Target: "done"}},
						"_":   {{Target: "done"}},
					},
				},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "same number") || !strings.Contains(err.Error(), "1") || !strings.Contains(err.Error(), "1.0") {
		t.Fatalf("duplicate numeric branches: %v", err)
	}
}

func TestBuiltinCompilerRejectsValueOrAsRequiredString(t *testing.T) {
	compiler := ir.NewBuiltin()
	compiler.RegisterActor(ir.Definition{
		Id:       "needString",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{"value": requiredField(ir.TypeString)}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "value",
		Exit:  "need",
		Nodes: []ir.NodeSpec{
			{
				Name:  "value",
				Actor: &ir.ActorSpec{Id: "ValueOr"},
				Contract: &ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{
					"T": {Type: ir.TypeString},
				}},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"need"},
					Keymaps: map[string]map[string]string{"need": {"result": "value"}},
				},
			},
			{Name: "need", Actor: &ir.ActorSpec{Id: "needString"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "string?") {
		t.Fatalf("ValueOr as required string: %v", err)
	}
}
