package runtime

import (
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestEmitEventAndListEventHistory(t *testing.T) {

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
	next("emit", []string{"history"}...)

	g, err := (&graph.Builder{}).
		AddActor("emit", EmitEvent{}, optionsFor("emit", nil)).
		AddActor("history", ListEventHistory{}, optionsFor("history", nil)).
		SetEntry("emit", nil).
		SetExit("history", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, events := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"name": objects.NewValue("progress"),
		"data": objects.NewValue(map[string]any{"step": 2}),
	}})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	var emitted bool
	for _, event := range events {
		if event.Name == graph.CustomEvent+"progress" && objects.ValueTo[float64](event.Data["step"]) == 2 {
			emitted = true
		}
	}
	history, _ := output["events"].([]any)
	var historyContainsCustom bool
	for _, item := range history {
		event, _ := item.(map[string]any)
		if event["name"] == graph.CustomEvent+"progress" {
			historyContainsCustom = true
		}
		if _, exists := event["data"]; !exists {
			t.Fatalf("history event lacks data: %#v", event)
		}
		if _, exists := event["meta"]; !exists {
			t.Fatalf("history event lacks meta: %#v", event)
		}
	}
	if !emitted || !historyContainsCustom {
		t.Fatalf("custom event missing: emitted=%v history=%#v", emitted, history)
	}
}

func TestEventNodesValidateInputs(t *testing.T) {
	requireNodeError(t, EmitEvent{}, nil, "input \"name\" is required")
	requireNodeError(t, EmitEvent{}, map[string]*objects.Value{"name": objects.NewValue(" ")}, "input \"name\" is required")
	requireNodeError(t, EmitEvent{}, map[string]*objects.Value{"name": objects.NewValue("event"), "data": objects.NewValue("bad")}, "requires workflow runtime context")
	requireNodeError(t, ListEventHistory{}, nil, "requires workflow runtime context")
}
