package runtime

import (
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/storer"
)

func TestSuspendResumesWithInjectedValue(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("suspend", Suspend{}, nil).
		SetEntry("suspend", nil).
		SetExit("suspend", nil).
		Build("runtime-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	store := storer.NewMemory()
	var taskId, checkpointId, firstStatus string
	first := g.Launch(graph.Config{
		Storer:   store,
		ThreadId: "runtime-suspend-thread",
		Input:    map[string]*objects.Value{"reason": objects.NewValue("waiting")},
	})
	if err := first.Range(func(event graph.Event) {
		switch event.Name {
		case graph.TaskStartEvent:
			if objects.ValueTo[string](event.Meta["_executor"]) == "suspend" {
				taskId = objects.ValueTo[string](event.Meta["_task_id"])
			}
		case graph.SuspendEvent:
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
			details := objects.ValueTo[map[string]*objects.Value](event.Data[taskId])
			message := objects.ValueTo[map[string]*objects.Value](details["message"])
			if objects.ValueTo[string](message["reason"]) != "waiting" {
				t.Fatalf("unexpected suspend message: %#v", message)
			}
		case graph.EofEvent:
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range first run: %v", err)
	}
	if firstStatus != graph.RuntimeStatusSuspended || taskId == "" || checkpointId == "" {
		t.Fatalf("unexpected suspended run: status=%q task=%q checkpoint=%q", firstStatus, taskId, checkpointId)
	}

	output, secondStatus, _ := runRuntimeGraph(t, g, graph.Config{
		Storer:       store,
		ThreadId:     "runtime-suspend-thread",
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"result": objects.NewValue("resumed")},
		},
	})
	if secondStatus != graph.RuntimeStatusCompleted || output["result"] != "resumed" {
		t.Fatalf("unexpected resumed run: status=%q output=%#v", secondStatus, output)
	}
}

func TestSuspendRejectsMissingContext(t *testing.T) {
	requireNodeError(t, Suspend{}, nil, "requires workflow runtime context")
}
