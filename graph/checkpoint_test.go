package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/objects"
)

type testStorer struct {
	writeFn func(context.Context, Checkpoint) error
	readFn  func(context.Context, string, string, string) (*Checkpoint, error)
}

func (s testStorer) Write(ctx context.Context, checkpoint Checkpoint) error {
	if s.writeFn == nil {
		return nil
	}
	return s.writeFn(ctx, checkpoint)
}

func (s testStorer) Read(ctx context.Context, graphId, threadId, checkpointId string) (*Checkpoint, error) {
	if s.readFn == nil {
		return nil, nil
	}
	return s.readFn(ctx, graphId, threadId, checkpointId)
}

func TestLaunchRejectsUnreadableCheckpoint(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-read")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	validState, err := json.Marshal(vessel{GraphId: g.id, GraphHash: g.hash, ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint", Status: StatusRunning, State: &state{}})
	if err != nil {
		t.Fatalf("encode valid checkpoint state: %v", err)
	}
	checkpoint := func(state, shared []byte) *Checkpoint {
		return &Checkpoint{
			GraphId: "checkpoint-read", ThreadId: "thread", RunId: "run", CheckpointId: "checkpoint",
			Status: StatusRunning, State: state, Shared: shared,
		}
	}
	tests := []struct {
		name       string
		storer     Storer
		reasonPart string
	}{
		{name: "missing", storer: newMemoryTestStorer(), reasonPart: "checkpoint not found"},
		{name: "corrupt state", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			return checkpoint([]byte(`{`), []byte(`{}`)), nil
		}}, reasonPart: "decode checkpoint state"},
		{name: "corrupt shared", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			return checkpoint([]byte(`{"Status":1,"State":{}}`), nil), nil
		}}, reasonPart: "decode checkpoint shared"},
		{name: "missing graph hash", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			return checkpoint([]byte(`{"Status":1,"State":{}}`), []byte(`{}`)), nil
		}}, reasonPart: "checkpoint graph hash is empty"},
		{name: "graph identity mismatch", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			value := checkpoint(validState, []byte(`{}`))
			value.GraphId = "other"
			return value, nil
		}}, reasonPart: "checkpoint graph id mismatch"},
		{name: "thread identity mismatch", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			value := checkpoint(validState, []byte(`{}`))
			value.ThreadId = "other"
			return value, nil
		}}, reasonPart: "checkpoint thread id mismatch"},
		{name: "checkpoint identity mismatch", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			value := checkpoint(validState, []byte(`{}`))
			value.CheckpointId = "other"
			return value, nil
		}}, reasonPart: "checkpoint id mismatch"},
		{name: "status mismatch", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			value := checkpoint(validState, []byte(`{}`))
			value.Status = StatusSuspended
			return value, nil
		}}, reasonPart: "checkpoint status mismatch"},
		{name: "read failure", storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			return nil, errors.New("storage unavailable")
		}}, reasonPart: "storage unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var eof Event
			var started bool
			run := g.Launch(Config{Storer: tt.storer, ThreadId: "thread", CheckpointId: "checkpoint"})
			if err := run.Range(func(event Event) {
				if event.Name == TaskStartEvent {
					started = true
				}
				if event.Name == EofEvent {
					eof = event
				}
			}); err != nil {
				t.Fatalf("range events: %v", err)
			}
			if started {
				t.Fatal("node started after checkpoint initialization failed")
			}
			if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusFailed {
				t.Fatalf("unexpected status: %q", status)
			}
			if reason := objects.ValueTo[string](eof.Data["reason"]); !strings.Contains(reason, tt.reasonPart) {
				t.Fatalf("unexpected reason: %q", reason)
			}
		})
	}
}

func TestCheckpointRejectsChangedGraphStructure(t *testing.T) {
	firstGraph, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).Suspend(nil)
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("checkpoint-graph-hash")
	if err != nil {
		t.Fatalf("build first graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := firstGraph.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended || first.rt.CheckpointId == "" {
		t.Fatalf("first graph did not save suspended state: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}

	var calls atomic.Int32
	changedGraph, err := (&Builder{}).
		AddFuncActor("changed", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			return nil, nil
		}, nil).
		SetEntry("changed", nil).
		SetExit("changed", nil).
		Build("checkpoint-graph-hash")
	if err != nil {
		t.Fatalf("build changed graph: %v", err)
	}
	var eof Event
	run := changedGraph.Launch(Config{Storer: storer, ThreadId: "thread", CheckpointId: first.rt.CheckpointId})
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			eof = event
		}
	}); err != nil {
		t.Fatalf("range changed graph events: %v", err)
	}
	if calls.Load() != 0 {
		t.Fatalf("changed graph executed before checkpoint validation: %d", calls.Load())
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if reason := objects.ValueTo[string](eof.Data["reason"]); !strings.Contains(reason, "checkpoint graph hash mismatch") {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

func TestCheckpointRejectsMissingOpId(t *testing.T) {
	var calls atomic.Int32
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls.Add(1)
			GetSpirit(ctx).Suspend(nil)
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("checkpoint-op-id-required")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	stored := newMemoryTestStorer()
	first := g.Launch(Config{Storer: stored, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected first status: %q", status)
	}
	checkpoint, err := stored.Read(context.Background(), g.id, "thread", first.rt.CheckpointId)
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	var snapshot vessel
	if err := json.Unmarshal(checkpoint.State, &snapshot); err != nil {
		t.Fatalf("decode checkpoint: %v", err)
	}
	snapshot.State.Frames[0].Tasks[0].OpId = ""
	checkpoint.State, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatalf("encode checkpoint: %v", err)
	}
	second := g.Launch(Config{
		Storer: testStorer{readFn: func(context.Context, string, string, string) (*Checkpoint, error) {
			return checkpoint, nil
		}},
		ThreadId:     "thread",
		CheckpointId: checkpoint.CheckpointId,
	})
	if status := runStatus(second); status != RuntimeStatusFailed {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if calls.Load() != 1 {
		t.Fatalf("node executed from invalid checkpoint: %d", calls.Load())
	}
	var reason string
	for _, event := range second.History() {
		if event.Name == EofEvent {
			reason = objects.ValueTo[string](event.Data["reason"])
		}
	}
	if !strings.Contains(reason, "task identity is incomplete") {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

func TestCompletedCheckpointSharedCanCrossGraphStructure(t *testing.T) {
	firstGraph, err := (&Builder{}).
		AddFuncActor("seed", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, GetSpirit(ctx).SetShared("sharedValue", objects.NewValue("saved"))
		}, nil).
		SetEntry("seed", nil).
		SetExit("seed", nil).
		Build("checkpoint-shared-cross-graph")
	if err != nil {
		t.Fatalf("build first graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := firstGraph.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusCompleted || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first checkpoint: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}

	var sharedValue string
	changedGraph, err := (&Builder{}).
		AddFuncActor("read", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sharedValue = objects.ValueTo[string](GetSpirit(ctx).GetShared([]string{"sharedValue"})[0])
			return nil, nil
		}, nil).
		SetEntry("read", nil).
		SetExit("read", nil).
		Build("checkpoint-shared-cross-graph")
	if err != nil {
		t.Fatalf("build changed graph: %v", err)
	}
	if firstGraph.hash == changedGraph.hash {
		t.Fatal("changed graph produced the same checkpoint hash")
	}
	if status := runStatus(changedGraph.Launch(Config{
		Storer: storer, ThreadId: "thread", CheckpointId: first.rt.CheckpointId,
	})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected changed graph status: %q", status)
	}
	if sharedValue != "saved" {
		t.Fatalf("changed graph did not inherit shared state: %q", sharedValue)
	}
}

func TestCheckpointSupportsEmptyGraphId(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				sp.Suspend(nil)
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.id != "" {
		t.Fatalf("unexpected graph id: %q", g.id)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first run: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}
	checkpoint, err := storer.Read(context.Background(), "", "thread", first.rt.CheckpointId)
	if err != nil {
		t.Fatalf("read checkpoint: %v", err)
	}
	if checkpoint == nil || checkpoint.GraphId != "" {
		t.Fatalf("unexpected checkpoint: %#v", checkpoint)
	}
	taskId := first.rt.Tasks()[0].Id
	second := g.Launch(Config{
		Storer: storer, ThreadId: "thread", CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{taskId: {"resume": objects.NewValue(true)}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
}

func TestCheckpointEnvelopeRebindsClonedState(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).Suspend(nil)
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("checkpoint-envelope")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	sourceRun := g.Launch(Config{Storer: storer, ThreadId: "source-thread"})
	if status := runStatus(sourceRun); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected source status: %q", status)
	}
	source, err := storer.Read(context.Background(), g.id, "source-thread", sourceRun.rt.CheckpointId)
	if err != nil {
		t.Fatalf("read source checkpoint: %v", err)
	}
	fork := cloneTestCheckpoint(*source)
	fork.ThreadId = "fork-thread"
	fork.RunId = "fork-run"
	fork.CheckpointId = "fork-checkpoint"
	if err := storer.Write(context.Background(), fork); err != nil {
		t.Fatalf("write fork checkpoint: %v", err)
	}

	restored := &runtime{}
	restored.init(nil, g, objects.NewPipe[Event](), &atomic.Bool{}, nil, storer, fork.ThreadId, fork.CheckpointId, nil, nil, nil)
	defer restored.cancel()
	if restored.initErr != nil {
		t.Fatalf("load fork checkpoint: %v", restored.initErr)
	}
	if restored.GraphId != fork.GraphId || restored.ThreadId != fork.ThreadId || restored.RunId != fork.RunId || restored.CheckpointId != fork.CheckpointId {
		t.Fatalf("fork identity was not rebound: graph=%q thread=%q run=%q checkpoint=%q", restored.GraphId, restored.ThreadId, restored.RunId, restored.CheckpointId)
	}
	for _, key := range []string{"_graph_id", "_thread_id", "_run_id", "_node_path", "_checkpoint_id"} {
		if _, exists := restored.State.Meta[key]; exists {
			t.Fatalf("runtime identity leaked into state meta: %s", key)
		}
	}
	restored.internalEvent(Event{Name: SuspendEvent})
	event := restored.listEventHistory()[0]
	if objects.ValueTo[string](event.Meta["_graph_id"]) != fork.GraphId || objects.ValueTo[string](event.Meta["_thread_id"]) != fork.ThreadId || objects.ValueTo[string](event.Meta["_run_id"]) != fork.RunId || objects.ValueTo[string](event.Meta["_checkpoint_id"]) != fork.CheckpointId {
		t.Fatalf("event did not use rebound identity: %#v", event.Meta)
	}
}

func TestCheckpointReadHonorsCanceledRunContext(t *testing.T) {
	var nodeCalls atomic.Int32
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			nodeCalls.Add(1)
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-read-context")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var readCanceled atomic.Bool
	storer := testStorer{readFn: func(ctx context.Context, _, _, _ string) (*Checkpoint, error) {
		readCanceled.Store(errors.Is(ctx.Err(), context.Canceled))
		return nil, ctx.Err()
	}}
	if status := runStatus(g.LaunchContext(ctx, Config{Storer: storer, ThreadId: "thread"})); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	if !readCanceled.Load() || nodeCalls.Load() != 0 {
		t.Fatalf("canceled read continued execution: readCanceled=%v nodeCalls=%d", readCanceled.Load(), nodeCalls.Load())
	}
}

func TestStorerReceivesRunContext(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-context")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	key := struct{}{}
	ctx := context.WithValue(context.Background(), key, "value")
	var readContext, writeContext atomic.Bool
	storer := testStorer{
		readFn: func(ctx context.Context, _, _, _ string) (*Checkpoint, error) {
			readContext.Store(ctx.Value(key) == "value")
			return nil, nil
		},
		writeFn: func(ctx context.Context, _ Checkpoint) error {
			writeContext.Store(ctx.Value(key) == "value")
			return nil
		},
	}
	if status := runStatus(g.LaunchContext(ctx, Config{Storer: storer, ThreadId: "thread"})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if !readContext.Load() || !writeContext.Load() {
		t.Fatalf("run context was not propagated: read=%v write=%v", readContext.Load(), writeContext.Load())
	}
}

func TestCheckpointWriteCancellationPreservesCanceledState(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-write-cancel")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := make(chan struct{})
	var writes atomic.Int32
	var storedStatus atomic.Int32
	storer := testStorer{writeFn: func(ctx context.Context, checkpoint Checkpoint) error {
		switch writes.Add(1) {
		case 1:
			close(started)
			<-ctx.Done()
			return ctx.Err()
		case 2:
			if err := ctx.Err(); err != nil {
				return fmt.Errorf("canceled final checkpoint context: %w", err)
			}
			storedStatus.Store(int32(checkpoint.Status))
			return nil
		default:
			return fmt.Errorf("unexpected checkpoint write")
		}
	}}
	run := g.Launch(Config{
		SysConfig: SysConfig{CheckpointPolicy: &CheckpointPolicy{StepInterval: 1, FailureMode: CheckpointStrict}},
		Storer:    storer,
		ThreadId:  "thread",
	})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("checkpoint write did not start")
	}
	run.Cancel()
	if status := runStatus(run); status != RuntimeStatusCanceled {
		t.Fatalf("unexpected status: %q", status)
	}
	if writes.Load() != 2 || int(storedStatus.Load()) != StatusCanceled || run.rt.CheckpointId == "" {
		t.Fatalf("canceled state was not saved: writes=%d status=%d checkpoint=%q", writes.Load(), storedStatus.Load(), run.rt.CheckpointId)
	}
}

func TestStrictCheckpointPersistsOpIdBeforeNodeExecution(t *testing.T) {
	var persistedOpId atomic.Value
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			opId := GetSpirit(ctx).OpId()
			persisted, _ := persistedOpId.Load().(string)
			if opId == "" || persisted != opId {
				return nil, fmt.Errorf("operation identity was not persisted before execution: current=%q persisted=%q", opId, persisted)
			}
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-op-id")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := testStorer{writeFn: func(_ context.Context, checkpoint Checkpoint) error {
		var snapshot vessel
		if err := json.Unmarshal(checkpoint.State, &snapshot); err != nil {
			return err
		}
		for _, task := range snapshot.State.Frames[0].Tasks {
			if task.Request != nil && task.Request.Target == "work" {
				persistedOpId.Store(task.OpId)
			}
		}
		return nil
	}}
	run := g.Launch(Config{
		SysConfig: SysConfig{CheckpointPolicy: &CheckpointPolicy{StepInterval: 1, FailureMode: CheckpointStrict}},
		Storer:    storer,
		ThreadId:  "thread",
	})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestCheckpointPolicyStepInterval(t *testing.T) {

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
	next("first", []string{"second"}...)

	g, err := (&Builder{}).
		AddFuncActor("first", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("first", nil)).
		AddFuncActor("second", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("second", nil)).
		SetEntry("first", nil).
		SetExit("second", nil).
		Build("checkpoint-interval")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	tests := []struct {
		name       string
		policy     *CheckpointPolicy
		wantWrites int
	}{
		{name: "default every step", wantWrites: 4},
		{name: "terminal only", policy: &CheckpointPolicy{}, wantWrites: 1},
		{name: "every three steps and terminal", policy: &CheckpointPolicy{StepInterval: 3}, wantWrites: 2},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var checkpoints []Checkpoint
			storer := testStorer{writeFn: func(_ context.Context, checkpoint Checkpoint) error {
				checkpoints = append(checkpoints, checkpoint)
				return nil
			}}
			run := g.Launch(Config{
				SysConfig: SysConfig{CheckpointPolicy: test.policy},
				Storer:    storer,
				ThreadId:  test.name,
			})
			if status := runStatus(run); status != RuntimeStatusCompleted {
				t.Fatalf("unexpected status: %q", status)
			}
			if len(checkpoints) != test.wantWrites {
				t.Fatalf("unexpected checkpoint writes: got %d want %d", len(checkpoints), test.wantWrites)
			}
			if checkpoints[len(checkpoints)-1].Status != StatusCompleted {
				t.Fatalf("terminal checkpoint status: %d", checkpoints[len(checkpoints)-1].Status)
			}
		})
	}
}

func TestCheckpointStrictWriteFailureStopsRun(t *testing.T) {
	tests := []struct {
		name      string
		interval  uint
		wantCalls int32
	}{
		{name: "stable step", interval: 1},
		{name: "terminal", interval: 0, wantCalls: 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var nodeCalls atomic.Int32
			g, err := (&Builder{}).
				AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					nodeCalls.Add(1)
					return nil, nil
				}, nil).
				SetEntry("work", nil).
				SetExit("work", nil).
				Build("checkpoint-strict-" + test.name)
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			writeCalls := 0
			storer := testStorer{writeFn: func(context.Context, Checkpoint) error {
				writeCalls++
				return errors.New("write unavailable")
			}}
			var eof Event
			var sawStore, sawError bool
			run := g.Launch(Config{
				SysConfig: SysConfig{CheckpointPolicy: &CheckpointPolicy{
					StepInterval: test.interval,
					FailureMode:  CheckpointStrict,
				}},
				Storer:   storer,
				ThreadId: "thread",
			})
			if err := run.Range(func(event Event) {
				switch event.Name {
				case StoreEvent:
					sawStore = !objects.ValueTo[bool](event.Data["success"])
				case ErrEvent:
					sawError = strings.Contains(objects.ValueTo[string](event.Data["errMsg"]), "checkpoint write failed: write unavailable")
				case EofEvent:
					eof = event
				}
			}); err != nil {
				t.Fatalf("range events: %v", err)
			}
			if writeCalls != 1 || !sawStore || !sawError {
				t.Fatalf("unexpected strict failure events: writes=%d store=%v error=%v", writeCalls, sawStore, sawError)
			}
			if calls := nodeCalls.Load(); calls != test.wantCalls {
				t.Fatalf("unexpected node calls: got %d want %d", calls, test.wantCalls)
			}
			if run.rt.Status != StatusFailed || run.rt.CheckpointId != "" {
				t.Fatalf("unexpected runtime state: status=%d checkpoint=%q", run.rt.Status, run.rt.CheckpointId)
			}
			if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusFailed {
				t.Fatalf("unexpected EOF status: %q", status)
			}
		})
	}
}

func TestCheckpointRejectsUnsupportedFailureMode(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-mode")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	writeCalls := 0
	run := g.Launch(Config{
		SysConfig: SysConfig{CheckpointPolicy: &CheckpointPolicy{FailureMode: "unknown"}},
		Storer: testStorer{writeFn: func(context.Context, Checkpoint) error {
			writeCalls++
			return nil
		}},
		ThreadId: "thread",
	})
	var eof Event
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if writeCalls != 0 {
		t.Fatalf("invalid policy wrote %d checkpoints", writeCalls)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if reason := objects.ValueTo[string](eof.Data["reason"]); !strings.Contains(reason, "unsupported checkpoint failure mode") {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

func TestCheckpointWriteFailureReportsEventAndContinues(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("checkpoint-write")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	writeCalls := 0
	storer := testStorer{writeFn: func(context.Context, Checkpoint) error {
		writeCalls++
		return errors.New("write unavailable")
	}}
	var eof Event
	failedStores := 0
	run := g.Launch(Config{
		SysConfig: SysConfig{CheckpointPolicy: &CheckpointPolicy{
			StepInterval: 1,
			FailureMode:  CheckpointBestEffort,
		}},
		Storer:   storer,
		ThreadId: "thread",
	})
	if err := run.Range(func(event Event) {
		if event.Name == StoreEvent {
			failedStores++
			if event.Data == nil || objects.ValueTo[bool](event.Data["success"]) ||
				!strings.Contains(objects.ValueTo[string](event.Data["errMsg"]), "write unavailable") {
				t.Fatalf("unexpected failed StoreEvent: %#v", event.Data)
			}
			if objects.ValueTo[int](event.Data["stateBytes"]) == 0 || objects.ValueTo[int](event.Data["sharedBytes"]) == 0 ||
				objects.ValueTo[string](event.Data["encodeDuration"]) == "" || objects.ValueTo[string](event.Data["writeDuration"]) == "" {
				t.Fatalf("StoreEvent omitted checkpoint metrics: %#v", event.Data)
			}
		}
		if event.Name == EofEvent {
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if writeCalls == 0 || failedStores != writeCalls {
		t.Fatalf("unexpected write result: calls=%d failedEvents=%d", writeCalls, failedStores)
	}
	if run.rt.CheckpointId != "" {
		t.Fatalf("failed checkpoint id was published: %q", run.rt.CheckpointId)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestCheckpointWriteFailureClearsLoadedCheckpointId(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).Suspend(nil)
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("checkpoint-clear-loaded-id")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected initial status: %q", status)
	}
	checkpointId := first.rt.CheckpointId
	if checkpointId == "" || len(first.rt.Tasks()) != 1 {
		t.Fatalf("initial suspend was not checkpointed: id=%q tasks=%d", checkpointId, len(first.rt.Tasks()))
	}
	taskId := first.rt.Tasks()[0].Id

	failingStorer := testStorer{
		readFn: storer.Read,
		writeFn: func(context.Context, Checkpoint) error {
			return errors.New("write unavailable")
		},
	}
	var eof Event
	var sawFailedStore, sawSuspend bool
	second := g.Launch(Config{
		Storer:       failingStorer,
		ThreadId:     "thread",
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"resume": objects.NewValue(true)},
		},
	})
	if err := second.Range(func(event Event) {
		switch event.Name {
		case StoreEvent:
			if !objects.ValueTo[bool](event.Data["success"]) {
				sawFailedStore = true
				if _, exists := event.Meta["_checkpoint_id"]; exists {
					t.Fatal("failed StoreEvent retained the loaded checkpoint id")
				}
			}
		case SuspendEvent:
			sawSuspend = true
			if _, exists := event.Meta["_checkpoint_id"]; exists {
				t.Fatal("SuspendEvent retained the loaded checkpoint id after save failure")
			}
		case EofEvent:
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if !sawFailedStore || !sawSuspend {
		t.Fatalf("missing failure or suspend event: store=%v suspend=%v", sawFailedStore, sawSuspend)
	}
	if second.rt.CheckpointId != "" {
		t.Fatalf("write failure retained loaded checkpoint id: %q", second.rt.CheckpointId)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestSleepWakeDoesNotStoreEmptyRound(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).Sleep(20 * time.Millisecond)
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("sleep-empty-round")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	if status := runStatus(g.Launch(Config{Storer: storer, ThreadId: "sleep-empty"})); status != RuntimeStatusCompleted {
		t.Fatalf("status: %q", status)
	}
	storer.mu.RLock()
	defer storer.mu.RUnlock()
	steps := []int{}
	for _, checkpoint := range storer.checkpoints {
		if checkpoint.ThreadId != "sleep-empty" {
			continue
		}
		var vessel struct {
			StepCount int
		}
		if err := json.Unmarshal(checkpoint.State, &vessel); err != nil {
			t.Fatalf("decode checkpoint: %v", err)
		}
		steps = append(steps, vessel.StepCount)
	}
	slices.Sort(steps)
	seen := map[int]struct{}{}
	for _, step := range steps {
		if _, exists := seen[step]; exists {
			t.Fatalf("empty round stored step %d again: %v", step, steps)
		}
		seen[step] = struct{}{}
	}
	if len(steps) == 0 {
		t.Fatal("sleep run stored no checkpoint")
	}
}

func TestResumeWithoutNewWorkDoesNotStoreCheckpoint(t *testing.T) {
	storer := newMemoryTestStorer()
	count := func() int {
		storer.mu.RLock()
		defer storer.mu.RUnlock()
		return len(storer.checkpoints)
	}
	t.Run("idle", func(t *testing.T) {
		g, err := (&Builder{}).
			AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
				GetSpirit(ctx).TakeMails([]string{"end"}, true)
				return nil, nil
			}, nil).
			SetEntry("wait", nil).
			SetExit("wait", nil).
			Build("idle-empty-resume")
		if err != nil {
			t.Fatalf("build graph: %v", err)
		}
		first := g.Launch(Config{Storer: storer, ThreadId: "idle-empty"})
		if status := runStatus(first); status != RuntimeStatusIdle {
			t.Fatalf("first status: %q", status)
		}
		stored := count()
		steps := first.rt.StepCount
		resumed := g.Launch(Config{Storer: storer, ThreadId: "idle-empty", CheckpointId: first.rt.CheckpointId})
		if status := runStatus(resumed); status != RuntimeStatusIdle {
			t.Fatalf("resume status: %q", status)
		}
		if count() != stored || resumed.rt.StepCount != steps {
			t.Fatalf("empty idle resume stored a checkpoint: checkpoints %d -> %d steps %d -> %d", stored, count(), steps, resumed.rt.StepCount)
		}
	})
	t.Run("suspended", func(t *testing.T) {
		g, err := (&Builder{}).
			AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
				GetSpirit(ctx).Suspend(nil)
				return nil, nil
			}, nil).
			SetEntry("wait", nil).
			SetExit("wait", nil).
			Build("suspend-empty-resume")
		if err != nil {
			t.Fatalf("build graph: %v", err)
		}
		first := g.Launch(Config{Storer: storer, ThreadId: "suspend-empty"})
		if status := runStatus(first); status != RuntimeStatusSuspended {
			t.Fatalf("first status: %q", status)
		}
		stored := count()
		steps := first.rt.StepCount
		resumed := g.Launch(Config{Storer: storer, ThreadId: "suspend-empty", CheckpointId: first.rt.CheckpointId})
		if status := runStatus(resumed); status != RuntimeStatusSuspended {
			t.Fatalf("resume status: %q", status)
		}
		if count() != stored || resumed.rt.StepCount != steps {
			t.Fatalf("empty suspended resume stored a checkpoint: checkpoints %d -> %d steps %d -> %d", stored, count(), steps, resumed.rt.StepCount)
		}
	})
}

func TestLaunchResumesIdleCheckpointWithMails(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).TakeMails([]string{"end"}, true)
			return nil, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("wait", nil).
		SetExit("_exit", nil).
		Build("idle-mail-resume")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "idle-mail-thread"})
	idle := make(chan struct{})
	go func() {
		_ = first.Range(func(event Event) {
			if event.Name == IdleEvent {
				select {
				case <-idle:
				default:
					close(idle)
				}
			}
		})
	}()
	select {
	case <-idle:
	case <-time.After(time.Second):
		t.Fatal("first launch did not idle")
	}
	if first.rt.CheckpointId == "" {
		t.Fatal("idle checkpoint was not stored")
	}
	checkpointId := first.rt.CheckpointId
	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "idle-mail-thread",
		CheckpointId: checkpointId,
		Mails:        []Mail{{Type: "end"}},
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted {
		t.Fatalf("idle checkpoint did not resume from launch mails: %q", status)
	}
	first.Cancel()
}

func TestLaunchAppendsMailsOnANewRun(t *testing.T) {
	var got []Mail
	g, err := (&Builder{}).
		AddFuncActor("take", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if objects.ValueTo[string](input["name"]) != "kept" {
				return nil, fmt.Errorf("start input changed: %#v", input)
			}
			got = GetSpirit(ctx).TakeMails([]string{"note", "ignored"}, false)
			return nil, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("take", nil).
		SetExit("_exit", nil).
		Build("launch-mails-new-run")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{
		Input: map[string]*objects.Value{
			"name":  objects.NewValue("kept"),
			"mails": objects.NewValue([]Mail{{Type: "ignored"}}),
		},
		Mails: []Mail{{Type: "note"}},
	})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if len(got) != 1 || got[0].Type != "note" {
		t.Fatalf("launch mails were not the mailbox input: %#v", got)
	}
}

func TestLaunchAppendsMailsWhenResumingSuspended(t *testing.T) {
	var runs atomic.Int32
	var got []Mail
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			got = sp.TakeMails([]string{"note"}, false)
			if runs.Add(1) == 1 {
				sp.Suspend(nil)
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("launch-mails-suspended")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "suspended-mails"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected first status: %q", status)
	}
	if len(got) != 0 {
		t.Fatalf("first run read mail from nowhere: %#v", got)
	}
	task := first.rt.Tasks()[0]
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "suspended-mails",
		CheckpointId: first.rt.CheckpointId,
		Mails:        []Mail{{Type: "note"}},
		ResumeInput: map[string]map[string]*objects.Value{
			task.Id: {"ok": objects.NewValue(true)},
		},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("suspended resume did not take launch mails: %q", status)
	}
	if len(got) != 1 || got[0].Type != "note" {
		t.Fatalf("suspended resume did not append launch mails: %#v", got)
	}
}

func idleMailSubgraph(t *testing.T, name string) *Graph {
	t.Helper()
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			GetSpirit(ctx).TakeMails([]string{"end"}, true)
			return nil, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("wait", nil).
		SetExit("_exit", nil).
		Build(name)
	if err != nil {
		t.Fatalf("build %s: %v", name, err)
	}
	return g
}

func graphTaskByCode(rt *runtime, code int) *task {
	var found *task
	var walk func(*runtime)
	walk = func(rt *runtime) {
		if rt == nil || found != nil {
			return
		}
		for _, t := range rt.Tasks() {
			if t != nil && t.Response != nil && t.Response.Code == code {
				found = t
				return
			}
			if t != nil {
				walk(t.SubRt)
			}
		}
	}
	walk(rt)
	return found
}

func TestResumeMailsWakesIdleSubgraph(t *testing.T) {
	sub := idleMailSubgraph(t, "resume-mails-sub")
	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("resume-mails-parent")
	if err != nil {
		t.Fatalf("build parent: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "resume-mails"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("parent did not suspend: %q", status)
	}
	idleTask := graphTaskByCode(first.rt, taskSubGraphIdleCode)
	if idleTask == nil {
		t.Fatal("idle graph task was not kept")
	}
	var resume string
	for _, event := range first.History() {
		if event.Name != SuspendEvent {
			continue
		}
		details := objects.ValueTo[map[string]*objects.Value](event.Data[idleTask.Id])
		resume = objects.ValueTo[string](details["resume"])
	}
	if resume != "mails" {
		t.Fatalf("SuspendEvent resume: %q", resume)
	}
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-mails",
		CheckpointId: first.rt.CheckpointId,
		Mails:        []Mail{{Type: "ignored"}},
		ResumeMails:  map[string][]Mail{idleTask.Id: {{Type: "end"}}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("resume mails did not reach the idle subgraph: %q", status)
	}
}

func TestIdleSubgraphStaysSuspendedWithoutResumeMails(t *testing.T) {
	sub := idleMailSubgraph(t, "resume-mails-hold-sub")
	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("resume-mails-hold-parent")
	if err != nil {
		t.Fatalf("build parent: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "resume-mails-hold"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("parent did not suspend: %q", status)
	}
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-mails-hold",
		CheckpointId: first.rt.CheckpointId,
		Mails:        []Mail{{Type: "end"}},
	})
	if status := runStatus(second); status != RuntimeStatusSuspended {
		t.Fatalf("main mails resumed the idle subgraph: %q", status)
	}
}

func TestResumeMailsWrongTypeDoesNotReplay(t *testing.T) {
	sub := idleMailSubgraph(t, "resume-mails-wrong-sub")
	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("resume-mails-wrong-parent")
	if err != nil {
		t.Fatalf("build parent: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "resume-mails-wrong"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("parent did not suspend: %q", status)
	}
	idleTask := graphTaskByCode(first.rt, taskSubGraphIdleCode)
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-mails-wrong",
		CheckpointId: first.rt.CheckpointId,
		ResumeMails:  map[string][]Mail{idleTask.Id: {{Type: "other"}}},
	})
	if status := runStatus(second); status != RuntimeStatusSuspended {
		t.Fatalf("unmatched mail completed the subgraph: %q", status)
	}
	again := graphTaskByCode(second.rt, taskSubGraphIdleCode)
	if again == nil || len(again.resumeMails) != 0 || (again.Request != nil && len(again.Request.Mails) != 0) {
		t.Fatalf("resume mails stayed on the task: %#v", again)
	}
	third := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-mails-wrong",
		CheckpointId: second.rt.CheckpointId,
	})
	if status := runStatus(third); status != RuntimeStatusSuspended {
		t.Fatalf("cleared resume mails ran again: %q", status)
	}
}

func TestResumeMailsReachesNestedIdleSubgraph(t *testing.T) {
	inner := idleMailSubgraph(t, "resume-mails-inner")
	middle, err := (&Builder{}).
		AddGraphActor("inner", func() (*Graph, error) { return inner, nil }, nil).
		SetEntry("inner", nil).
		SetExit("inner", nil).
		Build("resume-mails-middle")
	if err != nil {
		t.Fatalf("build middle: %v", err)
	}
	outer, err := (&Builder{}).
		AddGraphActor("middle", func() (*Graph, error) { return middle, nil }, nil).
		SetEntry("middle", nil).
		SetExit("middle", nil).
		Build("resume-mails-outer")
	if err != nil {
		t.Fatalf("build outer: %v", err)
	}
	storer := newMemoryTestStorer()
	first := outer.Launch(Config{Storer: storer, ThreadId: "resume-mails-nested"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("outer did not suspend: %q", status)
	}
	idleTask := graphTaskByCode(first.rt, taskSubGraphIdleCode)
	if idleTask == nil {
		t.Fatal("nested idle graph task was not kept")
	}
	second := outer.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-mails-nested",
		CheckpointId: first.rt.CheckpointId,
		ResumeMails:  map[string][]Mail{idleTask.Id: {{Type: "end"}}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("resume mails did not reach the nested idle subgraph: %q", status)
	}
}

func TestResumeInputIsConsumedWhenTaskSuspendsAgain(t *testing.T) {
	var runs atomic.Int32
	g, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			runs.Add(1)
			sp := GetSpirit(ctx)
			resume := sp.ResumeValue()
			if !objects.ValueTo[bool](resume["finish"]) {
				sp.Suspend(map[string]*objects.Value{"step": objects.NewValue(runs.Load())})
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("resume-input-consumed")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "resume-input-consumed-thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected first status: %q", status)
	}
	waitTask := first.rt.Tasks()[0]
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-input-consumed-thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			waitTask.Id: {"finish": objects.NewValue(false)},
		},
	})
	if status := runStatus(second); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected second status: %q", status)
	}
	third := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-input-consumed-thread",
		CheckpointId: second.rt.CheckpointId,
	})
	if status := runStatus(third); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected launch without new input: %q", status)
	}
	if runs.Load() != 2 {
		t.Fatalf("stale ResumeInput reran suspended task: %d", runs.Load())
	}

	fourth := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "resume-input-consumed-thread",
		CheckpointId: third.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			waitTask.Id: {"finish": objects.NewValue(true)},
		},
	})
	if status := runStatus(fourth); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected final status: %q", status)
	}
}

func TestSubGraphSuspendWaitsForRunnableResumeState(t *testing.T) {
	sub, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				sp.Suspend(map[string]*objects.Value{"wait": objects.NewValue(true)})
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("subgraph-runnable-resume-state")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "background"}, {Target: "foreground"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"background", "foreground"}}).
		AddGraphActor("background", func() (*Graph, error) { return sub, nil }, &NodeOptions{Dock: true}).
		AddFuncActor("foreground", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if !objects.ValueTo[bool](input["retry"]) {
				panic("foreground failed")
			}
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("foreground", nil).
		AddAsync("source", []string{"background"}).
		Build("subgraph-suspend-runnable-resume")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "subgraph-runnable-resume-thread"})
	if status := runStatus(first); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected first status: %q", status)
	}
	var nodeErrors map[string]*objects.Value
	for _, event := range first.History() {
		if event.Name == NodeErrEvent {
			nodeErrors = event.Data
		}
	}
	if len(nodeErrors) != 1 {
		t.Fatalf("suspended task leaked into node errors: %#v", nodeErrors)
	}
	for _, value := range nodeErrors {
		details := objects.ValueTo[map[string]*objects.Value](value)
		if executor := objects.ValueTo[string](details["executor"]); executor != "foreground" {
			t.Fatalf("unexpected failed executor: %q", executor)
		}
	}
	var foregroundTask, backgroundTask *task
	for _, task := range first.rt.Tasks() {
		if task == nil || task.Request == nil {
			continue
		}
		switch task.Request.Target {
		case "foreground":
			foregroundTask = task
		case "background":
			backgroundTask = task
		}
	}
	if foregroundTask == nil || backgroundTask == nil || backgroundTask.SubRt == nil || len(backgroundTask.SubRt.Tasks()) != 1 {
		t.Fatalf("unexpected suspended graph task: %#v", backgroundTask)
	}
	innerTaskId := backgroundTask.SubRt.Tasks()[0].Id
	subSteps := backgroundTask.SubRt.StepCount

	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "subgraph-runnable-resume-thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			foregroundTask.Id: {"retry": objects.NewValue(true)},
		},
	})
	if status := runStatus(second); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected failure-resume status: %q", status)
	}
	backgroundTask = second.rt.frameById(backgroundTask.FrameId).Tasks[0]
	if backgroundTask.SubRt == nil || backgroundTask.SubRt.StepCount != subSteps {
		t.Fatalf("subgraph resumed without runnable state: before=%d after=%d", subSteps, backgroundTask.SubRt.StepCount)
	}

	third := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "subgraph-runnable-resume-thread",
		CheckpointId: second.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			innerTaskId: {"resume": objects.NewValue(true)},
		},
	})
	if status := runStatus(third); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected subgraph resume status: %q", status)
	}
}

func TestCheckpointIdPersistsOutsideMetaAndOnlyScopesTerminalEvents(t *testing.T) {
	rt := &runtime{
		vessel: vessel{
			CheckpointId: "checkpoint-1",
			Shared:       map[string]*objects.Value{},
			State: &state{
				Meta: map[string]*objects.Value{"trace": objects.NewValue("value")},
			},
		},
		eventPipe: objects.NewPipe[Event](),
	}

	stateData, _, err := rt.dump()
	if err != nil {
		t.Fatalf("dump runtime: %v", err)
	}
	var snapshot vessel
	if err := json.Unmarshal(stateData, &snapshot); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if snapshot.CheckpointId != rt.CheckpointId {
		t.Fatalf("checkpoint id was not persisted: got %q want %q", snapshot.CheckpointId, rt.CheckpointId)
	}
	if _, exist := snapshot.State.Meta["_checkpoint_id"]; exist {
		t.Fatal("checkpoint id leaked into persisted meta")
	}

	for _, name := range []string{
		LaunchEvent,
		StoreEvent,
		StartEvent,
		TaskStartEvent,
		TaskEndEvent,
		ShareEvent,
		TakeMailsEvent,
		CustomEvent + "test",
		EndEvent,
		ErrEvent,
		NodeErrEvent,
		SuspendEvent,
		IdleEvent,
		EofEvent,
	} {
		rt.internalEvent(Event{Name: name})
	}

	for _, event := range rt.listEventHistory() {
		_, hasCheckpoint := event.Meta["_checkpoint_id"]
		wantCheckpoint := slices.Contains([]string{StoreEvent, ErrEvent, NodeErrEvent, SuspendEvent, IdleEvent}, event.Name)
		if hasCheckpoint != wantCheckpoint {
			t.Fatalf("unexpected checkpoint scope for %s: got %v want %v", event.Name, hasCheckpoint, wantCheckpoint)
		}
	}
	if _, exist := rt.State.Meta["_checkpoint_id"]; exist {
		t.Fatal("checkpoint id leaked into runtime meta")
	}
}

func TestPromiseStateAndAwaitSurviveSnapshot(t *testing.T) {
	graph := &Graph{hash: "test-graph-hash"}
	rt := &runtime{
		graph: graph,
		vessel: vessel{GraphHash: graph.hash, Status: StatusRunning, Shared: map[string]*objects.Value{}, State: &state{
			Meta: map[string]*objects.Value{},
			Frames: []*frame{{
				Id: MainFrameId, Dock: START, Status: StatusRunning,
				Backlog: map[string][]command{"entry": {{
					Route: Route{Target: "entry", Await: []string{"result"}}, FrameId: MainFrameId,
				}}},
			}},
			Promises: map[string]map[string]PromiseState{MainFrameId: {"result": {
				Id: "promise", Status: PromiseCompleted,
				Result: map[string]*objects.Value{"value": objects.NewValue("saved")},
			}}},
			FramePos: map[string]int{MainFrameId: 0}, Outputs: map[string]map[string]map[string]*objects.Value{},
			Rack: map[string]map[string]*objects.Value{}, Buffers: map[string]map[string]map[string]*objects.Value{},
		}},
	}
	stateData, sharedData, err := rt.dump()
	if err != nil {
		t.Fatalf("dump runtime: %v", err)
	}
	restored := &runtime{graph: graph}
	if err := restored.load(stateData, sharedData); err != nil {
		t.Fatalf("load runtime: %v", err)
	}
	promise := restored.State.Promises[MainFrameId]["result"]
	commands := restored.mainFrame().Backlog["entry"]
	if promise.Id != "promise" || promise.Status != PromiseCompleted || objects.ValueTo[string](promise.Result["value"]) != "saved" || len(commands) != 1 || !slices.Equal(commands[0].Await, []string{"result"}) {
		encoded, _ := json.Marshal(restored.State)
		t.Fatalf("Promise snapshot was not restored: %s", encoded)
	}
}

func TestPartialSubgraphResumeKeepsChildFrameSuspended(t *testing.T) {
	var runs atomic.Int32
	inner, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			runs.Add(1)
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil || !objects.ValueTo[bool](sp.ResumeValue()["go"]) {
				sp.Suspend(map[string]*objects.Value{"wait": objects.NewValue(true)})
			}
			return nil, nil
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build("partial-resume-inner")
	if err != nil {
		t.Fatalf("build inner: %v", err)
	}
	g, err := (&Builder{}).
		AddFuncRouter("gate", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "sub"}, {Target: "sib"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"sub", "sib"}}).
		AddGraphActor("sub", func() (*Graph, error) { return inner, nil }, &NodeOptions{Next: []string{"join"}}).
		AddFuncActor("sib", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if GetSpirit(ctx).ResumeValue() == nil {
				GetSpirit(ctx).Suspend(map[string]*objects.Value{"sib": objects.NewValue(true)})
			}
			return nil, nil
		}, &NodeOptions{Next: []string{"join"}}).
		AddFuncActor("join", nil, nil).
		SetEntry("gate", nil).
		SetExit("join", nil).
		Build("partial-resume-parent")
	if err != nil {
		t.Fatalf("build parent: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "partial-resume"})
	if status := runStatus(first); status != RuntimeStatusSuspended || runs.Load() != 1 {
		t.Fatalf("first suspend: status=%q runs=%d", status, runs.Load())
	}
	var innerTaskId, siblingTaskId string
	var childFrame *frame
	for _, task := range first.rt.Tasks() {
		if task == nil || task.Request == nil {
			continue
		}
		if task.Request.Target == "sib" {
			siblingTaskId = task.Id
		}
		if task.SubRt == nil {
			continue
		}
		for _, fr := range task.SubRt.frames() {
			if fr == nil {
				continue
			}
			childFrame = fr
			for _, child := range fr.Tasks {
				if child != nil && child.Request != nil && child.Request.Target == "wait" {
					innerTaskId = child.Id
				}
			}
		}
	}
	if innerTaskId == "" || siblingTaskId == "" || childFrame == nil || childFrame.Status != StatusSuspended {
		t.Fatalf("suspended batch: inner=%q sibling=%q frame=%#v", innerTaskId, siblingTaskId, childFrame)
	}
	partial := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "partial-resume",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			innerTaskId: {"go": objects.NewValue(true)},
		},
	})
	if status := runStatus(partial); status != RuntimeStatusSuspended || runs.Load() != 1 {
		t.Fatalf("partial resume ran the subgraph: status=%q runs=%d", status, runs.Load())
	}
	for _, task := range partial.rt.Tasks() {
		if task == nil || task.SubRt == nil {
			continue
		}
		for _, fr := range task.SubRt.frames() {
			if fr != nil && fr.Status != StatusSuspended {
				t.Fatalf("child frame was marked running: %#v", fr)
			}
		}
	}
	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "partial-resume",
		CheckpointId: partial.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			innerTaskId:   {"go": objects.NewValue(true)},
			siblingTaskId: {"go": objects.NewValue(true)},
		},
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted || runs.Load() != 2 {
		t.Fatalf("full resume: status=%q runs=%d", status, runs.Load())
	}
}
