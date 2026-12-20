package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestToolDefsLoadReadsTheCurrentMap(t *testing.T) {
	if _, _, err := (ToolDefs{}).Load(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "spec.ToolsGetter") {
		t.Fatalf("no tools: %v", err)
	}
	resource, key, err := (ToolDefs{Tools: func() map[string]spec.Tool { return nil }}).Load(context.Background(), nil)
	if err != nil || key != "toolDefsKey" {
		t.Fatalf("nil map load: %v %q", err, key)
	}
	if defs := resource.(spec.ToolDefsGetter)(); len(defs) != 0 {
		t.Fatalf("nil map: %#v", defs)
	}
	resource, key, err = (ToolDefs{Tools: func() map[string]spec.Tool { return map[string]spec.Tool{} }}).Load(context.Background(), nil)
	if err != nil || key != "toolDefsKey" {
		t.Fatalf("empty map load: %v %q", err, key)
	}
	if defs := resource.(spec.ToolDefsGetter)(); len(defs) != 0 {
		t.Fatalf("empty defs: %#v", defs)
	}

	tools := map[string]spec.Tool{}
	resource, _, err = (ToolDefs{Tools: func() map[string]spec.Tool { return tools }}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("load tool defs: %v", err)
	}
	lookup := resource.(spec.ToolDefsGetter)
	defs := lookup()
	if len(defs) != 0 {
		t.Fatalf("defs before add: %#v", defs)
	}
	tools["lookup"] = defTool{description: "sunny"}
	defs = lookup()
	if len(defs) != 1 || defs[0].Name != "lookup" || defs[0].Description != "sunny" {
		t.Fatalf("later entry: %#v", defs)
	}
	tools["lookup"] = nil
	defs = lookup()
	if len(defs) != 0 {
		t.Fatalf("nil tool: %#v", defs)
	}
	tools["lookup"] = defTool{name: "other", description: "renamed"}
	defs = lookup()
	if len(defs) != 1 || defs[0].Name != "lookup" || defs[0].Description != "renamed" {
		t.Fatalf("name mismatch: %#v", defs)
	}
}

func TestToolDefsGetterIgnoresSpare(t *testing.T) {
	resource, _, err := (ToolDefs{
		Tools: func() map[string]spec.Tool {
			return map[string]spec.Tool{"lookup": defTool{description: "from-func"}}
		},
		Spare: func(map[string]any) spec.ToolsGetter {
			t.Fatal("Spare was called")
			return nil
		},
	}).Load(context.Background(), nil)
	if err != nil {
		t.Fatalf("load tool defs: %v", err)
	}
	defs := resource.(spec.ToolDefsGetter)()
	if len(defs) != 1 || defs[0].Name != "lookup" || defs[0].Description != "from-func" {
		t.Fatalf("func defs: %#v", defs)
	}
}

func TestToolDefsSpareWithoutSpiritIsLoadError(t *testing.T) {
	_, _, err := (ToolDefs{Spare: func(map[string]any) spec.ToolsGetter {
		t.Fatal("Spare was called")
		return nil
	}}).Load(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "spec.ToolsGetter") {
		t.Fatalf("spare without spirit: %v", err)
	}
}

func TestToolDefsSpareReadsCurrentSlot(t *testing.T) {
	batch := map[string]spec.Tool{"lookup": defTool{description: "from-slot"}}
	compiled, err := (&graph.Builder{}).
		AddResource("defs", ToolDefs{Spare: func(slot map[string]any) spec.ToolsGetter {
			tools, _ := slot["batch"].(spec.ToolsGetter)
			return tools
		}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			"caller": {"toolDefsKey": "toolDefsKey"},
		}}).
		AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			resource, err := sp.GetResource(ctx, objects.ValueTo[string](input["toolDefsKey"]))
			if err != nil {
				return nil, err
			}
			defs := resource.(spec.ToolDefsGetter)()
			return map[string]*objects.Value{"value": objects.NewValue(defs)}, nil
		}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build tool defs graph: %v", err)
	}
	batchLookup := spec.ToolsGetter(func() map[string]spec.Tool { return batch })
	defs, errorMessage := launchToolDefs(t, compiled, map[string]any{"batch": batchLookup})
	if errorMessage != "" {
		t.Fatalf("slot defs: %s", errorMessage)
	}
	if len(defs) != 1 || defs[0].Name != "lookup" || defs[0].Description != "from-slot" {
		t.Fatalf("slot defs: %#v", defs)
	}
	batch["lookup"] = defTool{description: "later"}
	defs, errorMessage = launchToolDefs(t, compiled, map[string]any{"batch": batchLookup})
	if errorMessage != "" {
		t.Fatalf("later slot defs: %s", errorMessage)
	}
	if len(defs) != 1 || defs[0].Description != "later" {
		t.Fatalf("later slot defs: %#v", defs)
	}
	_, errorMessage = launchToolDefs(t, compiled, map[string]any{"batch": "nope"})
	if errorMessage == "" || !strings.Contains(errorMessage, "spec.ToolsGetter") {
		t.Fatalf("wrong slot type: %q", errorMessage)
	}
	defs, errorMessage = launchToolDefs(t, compiled, map[string]any{"batch": spec.ToolsGetter(func() map[string]spec.Tool { return nil })})
	if errorMessage != "" || len(defs) != 0 {
		t.Fatalf("nil slot map: %q %#v", errorMessage, defs)
	}
	defs, errorMessage = launchToolDefs(t, compiled, map[string]any{"batch": spec.ToolsGetter(func() map[string]spec.Tool {
		return map[string]spec.Tool{"lookup": nil}
	})})
	if errorMessage != "" {
		t.Fatalf("nil slot tool: %s", errorMessage)
	}
	if len(defs) != 0 {
		t.Fatalf("nil slot tool: %#v", defs)
	}
}

func launchToolDefs(t *testing.T, compiled *graph.Graph, slot map[string]any) ([]spec.ToolDef, string) {
	t.Helper()
	var output map[string]*objects.Value
	var errorMessage string
	_ = compiled.Launch(graph.Config{Slot: slot}).Range(func(event graph.Event) {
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
	return objects.ValueTo[[]spec.ToolDef](output["value"]), ""
}

type defTool struct {
	name        string
	description string
}

func (tool defTool) Def() spec.ToolDef {
	return spec.ToolDef{Name: tool.name, Description: tool.description}
}

func (defTool) Call(context.Context, string) []spec.Part { return nil }
