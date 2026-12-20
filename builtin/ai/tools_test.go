package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestToolsLoadIndexesTheSameMap(t *testing.T) {
	if _, _, err := (Tools{}).Load(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "spec.ToolsGetter") {
		t.Fatalf("no tools: %v", err)
	}
	resource, key, err := (Tools{Tools: func() map[string]spec.Tool { return nil }}).Load(context.Background(), nil)
	if err != nil || key != "toolKey" {
		t.Fatalf("nil map load: %v %q", err, key)
	}
	lookup, ok := resource.(spec.ToolGetter)
	if got := lookup("lookup"); !ok || lookup == nil || got != nil {
		t.Fatalf("nil map: %#v", got)
	}
	resource, key, err = (Tools{Tools: func() map[string]spec.Tool { return map[string]spec.Tool{} }}).Load(context.Background(), nil)
	if err != nil || key != "toolKey" {
		t.Fatalf("empty map load: %v %q", err, key)
	}
	lookup, ok = resource.(spec.ToolGetter)
	if got := lookup("lookup"); !ok || lookup == nil || got != nil {
		t.Fatalf("empty tools lookup: %#v", got)
	}

	tools := map[string]spec.Tool{}
	resource, _, err = (Tools{Tools: func() map[string]spec.Tool { return tools }}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("load tools: %v", err)
	}
	lookup = resource.(spec.ToolGetter)
	if got := lookup("lookup"); got != nil {
		t.Fatalf("name appeared before it was added: %#v", got)
	}
	tools["lookup"] = fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "sunny"}}}
	if got := lookup("lookup"); got == nil || got.Call(context.Background(), "")[0].Content != "sunny" {
		t.Fatalf("later entry was not visible: %#v", got)
	}
}

func TestToolsGetterIgnoresSpare(t *testing.T) {
	resource, _, err := (Tools{
		Tools: func() map[string]spec.Tool {
			return map[string]spec.Tool{
				"lookup": fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "from-func"}}},
			}
		},
		Spare: func(map[string]any) spec.ToolsGetter {
			t.Fatal("Spare was called")
			return nil
		},
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("load tools: %v", err)
	}
	got := resource.(spec.ToolGetter)("lookup")
	if got == nil || got.Call(context.Background(), "")[0].Content != "from-func" {
		t.Fatalf("func lookup: %#v", got)
	}
}

func TestToolsSpareWithoutSpiritIsLoadError(t *testing.T) {
	_, _, err := (Tools{Spare: func(map[string]any) spec.ToolsGetter {
		t.Fatal("Spare was called")
		return nil
	}}).Load(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "spec.ToolsGetter") {
		t.Fatalf("spare without spirit: %v", err)
	}
}

func TestToolsSpareReadsCurrentSlot(t *testing.T) {
	batch := map[string]spec.Tool{
		"lookup": fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "from-slot"}}},
	}
	compiled, err := (&graph.Builder{}).
		AddResource("tools", Tools{Spare: func(slot map[string]any) spec.ToolsGetter {
			tools, _ := slot["batch"].(spec.ToolsGetter)
			return tools
		}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolKey": "toolKey"},
		}}).
		AddActor("caller", ToolCaller{ToolKey: "other"}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build tools graph: %v", err)
	}
	batchLookup := spec.ToolsGetter(func() map[string]spec.Tool { return batch })
	parts, errorMessage := launchToolCallerSlot(t, compiled, spec.ToolCall{Id: "call-1", Name: "lookup"}, map[string]any{"batch": batchLookup})
	if errorMessage != "" {
		t.Fatalf("slot tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "from-slot" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("slot tool: %#v", parts)
	}
	batch["lookup"] = fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "later"}}}
	parts, errorMessage = launchToolCallerSlot(t, compiled, spec.ToolCall{Id: "call-2", Name: "lookup"}, map[string]any{"batch": batchLookup})
	if errorMessage != "" {
		t.Fatalf("later slot tool: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "later" {
		t.Fatalf("later slot tool: %#v", parts)
	}
	_, errorMessage = launchToolCallerSlot(t, compiled, spec.ToolCall{Id: "call-3", Name: "lookup"}, map[string]any{"batch": "nope"})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.ToolsGetter") {
		t.Fatalf("wrong slot type: %q", errorMessage)
	}
	parts, errorMessage = launchToolCallerSlot(t, compiled, spec.ToolCall{Id: "call-4", Name: "lookup"}, map[string]any{"batch": spec.ToolsGetter(func() map[string]spec.Tool { return nil })})
	if errorMessage != "" || len(parts) != 1 || parts[0].Content != "err : tool not found" {
		t.Fatalf("nil slot map: %q %#v", errorMessage, parts)
	}
}

func TestToolsResourceFeedsToolCaller(t *testing.T) {
	tools := map[string]spec.Tool{
		"lookup": fixedTool{parts: []spec.Part{{Type: spec.TextMessage, Content: "from-tools"}}},
	}
	compiled, err := (&graph.Builder{}).
		AddResource("tools", Tools{Tools: func() map[string]spec.Tool { return tools }}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"caller": {"toolKey": "toolKey"},
			},
		}).
		AddActor("caller", ToolCaller{ToolKey: "other"}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build tools graph: %v", err)
	}
	parts, errorMessage := launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}),
	})
	if errorMessage != "" {
		t.Fatalf("tools resource: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "from-tools" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("tools resource: %#v", parts)
	}
	parts, errorMessage = launchToolCaller(t, compiled, map[string]*objects.Value{
		"toolCall": objects.NewValue(spec.ToolCall{Id: "call-2", Name: "missing", Arguments: `{}`}),
	})
	if errorMessage != "" {
		t.Fatalf("missing name: %s", errorMessage)
	}
	if len(parts) != 1 || parts[0].Content != "err : tool not found" {
		t.Fatalf("missing name: %#v", parts)
	}
}

func launchToolCallerSlot(t *testing.T, compiled *graph.Graph, call spec.ToolCall, slot map[string]any) ([]spec.Part, string) {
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
	return objects.ValueTo[[]spec.Part](output[partsKey]), ""
}
