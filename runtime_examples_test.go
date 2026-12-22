package sillo_test

import (
	"sort"
	"testing"

	"github.com/wlimbok/sillo/example"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestKeymapWorkflowRoutesComputedResult(t *testing.T) {
	g, err := example.NewKeymapWorkflow()
	if err != nil {
		t.Fatalf("build keymap workflow: %v", err)
	}
	for _, test := range []struct {
		name        string
		left, right float64
		want        string
	}{
		{name: "pass", left: 3, right: 4, want: "accepted"},
		{name: "fail", left: 1, right: 2, want: "rejected"},
	} {
		t.Run(test.name, func(t *testing.T) {
			status := ""
			result := ""
			_ = g.Launch(graph.Config{Input: map[string]*objects.Value{
				"left":  objects.NewValue(test.left),
				"right": objects.NewValue(test.right),
			}}).Range(func(event graph.Event) {
				if event.Name == graph.EndEvent {
					output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
					result = objects.ValueTo[string](output["result"])
				}
				if event.Name == graph.EofEvent {
					status = objects.ValueTo[string](event.Data["status"])
				}
			})
			if status != graph.RuntimeStatusCompleted || result != test.want {
				t.Fatalf("unexpected result: status=%q result=%q", status, result)
			}
		})
	}
}

func TestPersistentAsyncReuseWorkflowHandlesMailAndShutdown(t *testing.T) {
	g, err := example.NewPersistentAsyncReuseWorkflow()
	if err != nil {
		t.Fatalf("build async reuse workflow: %v", err)
	}
	run := g.Launch(graph.Config{})
	if err := run.Post(
		"",
		graph.MainFrameId,
		graph.Mail{Type: "work", Body: map[string]*objects.Value{
			"left": objects.NewValue(5.0), "right": objects.NewValue(6.0),
		}},
		graph.Mail{Type: "shutdown"},
	); err != nil {
		t.Fatalf("post permanent-loop mails: %v", err)
	}
	values := []float64{}
	sharedResult := 0.0
	status := ""
	_ = run.Range(func(event graph.Event) {
		switch event.Name {
		case graph.CustomEvent + "work":
			values = append(values, objects.ValueTo[float64](event.Data["value"]))
		case graph.ShareEvent:
			shared := objects.ValueTo[map[string]*objects.Value](event.Data["values"])
			if shared["result"] != nil {
				sharedResult = objects.ValueTo[float64](shared["result"])
			}
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	sort.Float64s(values)
	if status != graph.RuntimeStatusCompleted || len(values) != 3 || values[0] != 3 || values[1] != 7 || values[2] != 11 {
		t.Fatalf("unexpected permanent-loop mail run: status=%q values=%#v", status, values)
	}
	if sharedResult != 3 && sharedResult != 7 && sharedResult != 11 {
		t.Fatalf("unexpected permanent-loop shared result: %v", sharedResult)
	}
}

func TestPersistentAsyncReuseWorkflowRunsIndependentFrames(t *testing.T) {
	g, err := example.NewPersistentAsyncReuseWorkflow()
	if err != nil {
		t.Fatalf("build async reuse workflow: %v", err)
	}
	run := g.Launch(graph.Config{})
	frames := map[string]struct{}{}
	values := []float64{}
	sharedResult := 0.0
	status := ""
	_ = run.Range(func(event graph.Event) {
		switch event.Name {
		case graph.TaskStartEvent:
			if objects.ValueTo[string](event.Meta["_executor"]) == "worker" {
				frame := objects.ValueTo[map[string]any](event.Meta["_frame"])
				frames[frame["id"].(string)] = struct{}{}
			}
		case graph.CustomEvent + "work":
			values = append(values, objects.ValueTo[float64](event.Data["value"]))
		case graph.ShareEvent:
			shared := objects.ValueTo[map[string]*objects.Value](event.Data["values"])
			if shared["result"] != nil {
				sharedResult = objects.ValueTo[float64](shared["result"])
			}
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	sort.Float64s(values)
	if status != graph.RuntimeStatusIdle || len(frames) != 2 {
		t.Fatalf("unexpected async idle run: status=%q frames=%#v", status, frames)
	}
	if len(values) != 2 || values[0] != 3 || values[1] != 7 {
		t.Fatalf("reused flow produced unexpected values: %#v", values)
	}
	if sharedResult != 3 && sharedResult != 7 {
		t.Fatalf("async shared result=%v", sharedResult)
	}
}
