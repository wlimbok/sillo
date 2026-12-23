package example

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
	"github.com/wlimbok/sillo/storer"
)

func TestRetryThenResume(t *testing.T) {
	var calls atomic.Int32
	g, err := (&graph.Builder{}).
		SetPolicy(graph.Policy{Retry: &graph.RetryPolicy{MaxAttempts: 1}}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if calls.Add(1) == 1 {
				return nil, errors.New("temporary failure")
			}
			return map[string]*objects.Value{"value": objects.NewValue("recovered")}, nil
		}, &graph.NodeOptions{Next: []string{"pause"}}).
		AddFuncActor("pause", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			if resume := sp.ResumeValue(); resume != nil {
				return resume, nil
			}
			sp.Suspend(input)
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("pause", nil).
		Build("resume-demo")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	store := storer.NewMemory()
	const thread = "resume-demo"
	var checkpointID, taskID, firstStatus string
	var retries int
	if err := g.Launch(graph.Config{Storer: store, ThreadId: thread}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.RetryEvent:
			retries++
		case graph.StoreEvent:
			if id := objects.ValueTo[string](event.Data["checkpointId"]); id != "" {
				checkpointID = id
			}
		case graph.SuspendEvent:
			for id := range event.Data {
				taskID = id
			}
		case graph.EofEvent:
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("first launch: %v", err)
	}
	if retries != 1 || firstStatus != graph.RuntimeStatusSuspended || checkpointID == "" || taskID == "" || calls.Load() != 2 {
		t.Fatalf("first launch: retries=%d status=%q checkpoint=%q task=%q calls=%d", retries, firstStatus, checkpointID, taskID, calls.Load())
	}

	var result, secondStatus string
	if err := g.Launch(graph.Config{
		Storer:       store,
		ThreadId:     thread,
		CheckpointId: checkpointID,
		ResumeInput: map[string]map[string]*objects.Value{
			taskID: {"value": objects.NewValue("resumed")},
		},
	}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			result = objects.ValueTo[string](output["value"])
		case graph.EofEvent:
			secondStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if secondStatus != graph.RuntimeStatusCompleted || result != "resumed" || calls.Load() != 2 {
		t.Fatalf("resume: status=%q result=%q calls=%d", secondStatus, result, calls.Load())
	}
}
