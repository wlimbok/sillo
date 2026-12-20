//go:build manual
// +build manual

package sillo_test

import (
	"context"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/storer"
)

func TestManualGraphSuspendResume(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("work", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			if resume := sp.ResumeValue(); resume != nil {
				return resume, nil
			}
			sp.Suspend(map[string]*objects.Value{"reason": objects.NewValue("waiting")})
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("manual-suspend-resume")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	store := storer.NewMemory()
	threadId := "manual-thread"
	var taskId, checkpointId, firstStatus string
	var suspendExecutor, suspendReason string
	first := g.Launch(graph.Config{Storer: store, ThreadId: threadId})
	if err := first.Range(func(event graph.Event) {
		switch event.Name {
		case graph.TaskStartEvent:
			if objects.ValueTo[string](event.Meta["_executor"]) == "work" {
				taskId = objects.ValueTo[string](event.Meta["_task_id"])
			}
		case graph.SuspendEvent:
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
			details := objects.ValueTo[map[string]*objects.Value](event.Data[taskId])
			suspendExecutor = objects.ValueTo[string](details["executor"])
			message := objects.ValueTo[map[string]*objects.Value](details["message"])
			suspendReason = objects.ValueTo[string](message["reason"])
		case graph.EofEvent:
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range first run: %v", err)
	}
	if firstStatus != graph.RuntimeStatusSuspended || taskId == "" || checkpointId == "" || suspendExecutor != "work" || suspendReason != "waiting" {
		t.Fatalf("unexpected suspended run: status=%q task=%q checkpoint=%q executor=%q reason=%q", firstStatus, taskId, checkpointId, suspendExecutor, suspendReason)
	}

	var output string
	var secondStatus string
	second := g.Launch(graph.Config{
		Storer:       store,
		ThreadId:     threadId,
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"result": objects.NewValue("resumed")},
		},
	})
	if err := second.Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			result := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			output = objects.ValueTo[string](result["result"])
		case graph.EofEvent:
			secondStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range resumed run: %v", err)
	}
	if secondStatus != graph.RuntimeStatusCompleted || output != "resumed" {
		t.Fatalf("unexpected resumed run: status=%q output=%q", secondStatus, output)
	}
}
