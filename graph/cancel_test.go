package graph

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

type launchContextKey struct{}

func TestLaunchContextPropagatesToNestedNodeAndRouter(t *testing.T) {
	const contextValue = "request-value"
	var nodeValue, routerValue string
	sub, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			nodeValue, _ = ctx.Value(launchContextKey{}).(string)
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("launch-context-sub")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}
	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, &NodeOptions{Next: []string{"subRouter"}}).
		AddFuncRouter("subRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(ctx context.Context, input map[string]*objects.Value) ([]Route, error) {
				routerValue, _ = ctx.Value(launchContextKey{}).(string)
				return []Route{{Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("sub", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("launch-context-parent")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	ctx := context.WithValue(context.Background(), launchContextKey{}, contextValue)
	if status := runStatus(g.LaunchContext(ctx, Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if nodeValue != contextValue || routerValue != contextValue {
		t.Fatalf("context was not propagated: node=%q router=%q", nodeValue, routerValue)
	}
}

func TestRunCancelStopsActiveAndQueuedTasks(t *testing.T) {
	started := make(chan struct{})
	lateWrite := make(chan error, 1)
	releaseNode := make(chan struct{})
	nodeDone := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseNode) }) })
	var queuedRan atomic.Bool

	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	optionsFor := func(name string, options *NodeOptions) *NodeOptions {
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
	next("_entry", []string{"a-active", "z-queued"}...)
	next("a-active", []string{"_exit"}...)
	next("z-queued", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncActor("a-active", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			close(started)
			<-ctx.Done()
			lateWrite <- sp.SetShared("late", objects.NewValue(true))
			<-releaseNode
			close(nodeDone)
			return map[string]*objects.Value{"ignored": objects.NewValue(true)}, nil
		}, optionsFor("a-active", nil)).
		AddFuncActor("z-queued", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			queuedRan.Store(true)
			return nil, nil
		}, optionsFor("z-queued", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		AddActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("run-cancel")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxParallelCount: 1}}})
	eventsCh := make(chan []Event, 1)
	go func() {
		events := []Event{}
		_ = run.Range(func(event Event) { events = append(events, event) })
		eventsCh <- events
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("active task did not start")
	}

	run.Cancel()
	run.Cancel()
	select {
	case err := <-lateWrite:
		if err != errTaskInactive {
			t.Fatalf("active task wrote after cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("active task did not observe context cancellation")
	}

	var events []Event
	select {
	case events = <-eventsCh:
	case <-time.After(time.Second):
		t.Fatal("canceled Run did not terminate")
	}
	if queuedRan.Load() {
		t.Fatal("task waiting for permit started after cancellation")
	}
	if len(events) < 2 || events[len(events)-2].Name != CancelEvent || events[len(events)-1].Name != EofEvent {
		t.Fatalf("unexpected terminal events: %#v", events)
	}
	if status := objects.ValueTo[string](events[len(events)-1].Data["status"]); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	if reason := objects.ValueTo[string](events[len(events)-1].Data["reason"]); reason != context.Canceled.Error() {
		t.Fatalf("unexpected reason: %q", reason)
	}
	for _, event := range events {
		if event.Name == ErrEvent || event.Name == NodeErrEvent || event.Name == SuspendEvent || event.Name == EndEvent {
			t.Fatalf("canceled Run emitted %s", event.Name)
		}
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	if len(frames) != 1 || frames[0].Status != StatusCanceled || frames[0].Error != context.Canceled.Error() {
		t.Fatalf("unexpected canceled frames: %#v", frames)
	}
	if len(run.rt.State.Outputs) != 0 || len(run.rt.State.Promises) != 0 || len(run.rt.State.Rack) != 0 || len(run.rt.State.Buffers) != 0 {
		t.Fatalf("canceled Run retained execution state: %#v", run.rt.State)
	}

	releaseOnce.Do(func() { close(releaseNode) })
	select {
	case <-nodeDone:
	case <-time.After(time.Second):
		t.Fatal("late node did not return")
	}
	if _, exists := run.rt.Shared["late"]; exists {
		t.Fatal("late node changed shared")
	}
}

func TestLaunchContextDeadlineCancelsRun(t *testing.T) {
	started := make(chan struct{})
	contextErr := make(chan error, 1)
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(started)
			<-ctx.Done()
			contextErr <- ctx.Err()
			return nil, ctx.Err()
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("context-deadline")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	run := g.LaunchContext(ctx, Config{})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}
	var eof Event
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	if reason := objects.ValueTo[string](eof.Data["reason"]); reason != context.DeadlineExceeded.Error() {
		t.Fatalf("unexpected reason: %q", reason)
	}
	select {
	case err := <-contextErr:
		if err != context.DeadlineExceeded {
			t.Fatalf("unexpected task context error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("task did not receive deadline")
	}
}

func TestRunCancelPropagatesIntoNestedRuntime(t *testing.T) {
	started := make(chan struct{})
	nestedCanceled := make(chan error, 1)
	sub, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(started)
			<-ctx.Done()
			nestedCanceled <- ctx.Err()
			return nil, ctx.Err()
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("cancel-nested-sub")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}
	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("cancel-nested-parent")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("nested task did not start")
	}
	run.Cancel()
	if status := runStatus(run); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	select {
	case err := <-nestedCanceled:
		if err != context.Canceled {
			t.Fatalf("unexpected nested context error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("nested task did not receive cancellation")
	}
}

func TestRunCancelStopsAsyncFrames(t *testing.T) {
	started := make(chan struct{})
	workerCanceled := make(chan error, 1)
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker"}, {Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "_exit"}}).
		AddFuncActor("worker", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(started)
			<-ctx.Done()
			workerCanceled <- ctx.Err()
			return nil, ctx.Err()
		}, &NodeOptions{Dock: true}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("source", nil).
		SetExit("_exit", nil).
		AddAsync("source", []string{"worker"}).
		Build("cancel-async-frame")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("async task did not start")
	}
	run.Cancel()
	if status := runStatus(run); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	select {
	case err := <-workerCanceled:
		if err != context.Canceled {
			t.Fatalf("unexpected async context error: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("async task did not receive cancellation")
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	for _, frame := range frames {
		if frame.Status != StatusCanceled {
			t.Fatalf("frame was not canceled: %#v", frame)
		}
	}
}

func TestRunCancelWinsOverSuspendRequest(t *testing.T) {
	started := make(chan struct{})
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("cancel-over-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}
	run.Suspend()
	run.Cancel()
	if status := runStatus(run); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestCanceledCheckpointIsTerminal(t *testing.T) {
	storer := newMemoryTestStorer()
	started := make(chan struct{})
	var calls atomic.Int64
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if calls.Add(1) == 1 {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("canceled-checkpoint")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("task did not start")
	}
	run.Cancel()
	var cancelEvent, eof Event
	if err := run.Range(func(event Event) {
		switch event.Name {
		case CancelEvent:
			cancelEvent = event
		case EofEvent:
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	checkpointID := run.rt.CheckpointId
	if checkpointID == "" {
		t.Fatal("canceled Run did not save a checkpoint")
	}
	if got := objects.ValueTo[string](cancelEvent.Meta["_checkpoint_id"]); got != checkpointID {
		t.Fatalf("CancelEvent checkpoint mismatch: got=%q want=%q", got, checkpointID)
	}
	checkpoint, err := storer.Read(context.Background(), "canceled-checkpoint", "thread", checkpointID)
	if err != nil {
		t.Fatalf("read canceled checkpoint: %v", err)
	}
	var snapshot vessel
	if err := json.Unmarshal(checkpoint.State, &snapshot); err != nil {
		t.Fatalf("decode canceled checkpoint: %v", err)
	}
	if snapshot.Status != StatusCanceled || snapshot.State == nil || len(snapshot.State.Frames) != 1 || snapshot.State.Frames[0].Status != StatusCanceled {
		t.Fatalf("unexpected canceled checkpoint: %#v", snapshot)
	}
	if len(snapshot.State.Frames[0].Tasks) != 0 || len(snapshot.State.Frames[0].Backlog) != 0 {
		t.Fatalf("canceled checkpoint retained work: %#v", snapshot.State.Frames[0])
	}

	for _, selection := range []string{checkpointID, checkpointID + "&" + checkpointID} {
		resumed := g.Launch(Config{Storer: storer, ThreadId: "thread", CheckpointId: selection})
		if status := runStatus(resumed); status != RuntimeStatusCompleted {
			t.Fatalf("canceled checkpoint %q resumed old execution: %q", selection, status)
		}
	}
	if calls.Load() != 3 {
		t.Fatalf("unexpected work executions: %d", calls.Load())
	}
}

func TestRunCancelDoesNotChangeCompletedRun(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("cancel-completed")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	eventCount := len(run.History())
	run.Cancel()
	run.Cancel()
	if run.rt.Status != StatusCompleted {
		t.Fatalf("Cancel changed completed status: %d", run.rt.Status)
	}
	if len(run.History()) != eventCount {
		t.Fatal("Cancel emitted events after Run completed")
	}
}

func TestCancelEventReasonIsStable(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g, err := (&Builder{}).
		AddFuncActor("unused", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			t.Fatal("node ran after context was canceled")
			return nil, nil
		}, nil).
		SetEntry("unused", nil).
		SetExit("unused", nil).
		Build("pre-canceled-context")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var reason string
	if err := g.LaunchContext(ctx, Config{}).Range(func(event Event) {
		if event.Name == CancelEvent {
			reason = objects.ValueTo[string](event.Data["reason"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if !strings.Contains(reason, "context canceled") {
		t.Fatalf("unexpected cancel reason: %q", reason)
	}
}
