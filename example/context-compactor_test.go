package example

import (
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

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
