package graph

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestFrameSuspendLetsOtherFramesFinishAndPreservesState(t *testing.T) {
	pauseStarted := make(chan struct{})
	var pauseOnce sync.Once
	var workerRuns atomic.Int32
	var unrelatedDone atomic.Bool
	var mainDone atomic.Bool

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
	next("worker", []string{"pause"}...)

	g, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue(true)}, nil
		}, optionsFor("source", &NodeOptions{Next: []string{"sourceRouter"}})).
		AddFuncRouter("sourceRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "workerResult"}, {Target: "unrelated"}, {Target: "main"}}, nil
			}
		})("", nil), optionsFor("source", &NodeOptions{Next: []string{"worker", "unrelated", "main"}})).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			workerRuns.Add(1)
			return map[string]*objects.Value{"worker": objects.NewValue("kept")}, nil
		}, optionsFor("worker", &NodeOptions{Dock: true})).
		AddFuncActor("pause", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				pauseOnce.Do(func() { close(pauseStarted) })
				sp.Suspend(map[string]*objects.Value{"waiting": objects.NewValue(true)})
			}
			return map[string]*objects.Value{"resumed": objects.NewValue(true)}, nil
		}, optionsFor("pause", nil)).
		AddFuncActor("unrelated", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-pauseStarted
			unrelatedDone.Store(true)
			return nil, nil
		}, optionsFor("unrelated", &NodeOptions{Dock: true})).
		AddFuncActor("main", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			mainDone.Store(true)
			return nil, nil
		}, optionsFor("main", nil)).
		SetEntry("source", nil).
		SetExit("main", nil).
		AddAsync("sourceRouter", []string{"worker", "unrelated"}).
		Build("frame-local-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "frame-local-suspend-thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected first status: %q", status)
	}
	if !mainDone.Load() || !unrelatedDone.Load() {
		t.Fatal("frame suspend stopped unrelated work")
	}
	if first.rt.CheckpointId == "" {
		t.Fatal("suspended runtime was not checkpointed")
	}

	var workerFrame *frame
	for _, fr := range first.rt.frames() {
		if fr != nil && fr.Dock == "worker" {
			workerFrame = fr
			break
		}
	}
	if workerFrame == nil || workerFrame.Status != StatusSuspended {
		frames, framesErr := first.Frames("")
		t.Fatalf("worker frame was not suspended: %#v err=%v", frames, framesErr)
	}
	if !slices.Contains(workerFrame.Resolved, "worker") ||
		objects.ValueTo[string](first.rt.State.Outputs[workerFrame.Id]["worker"]["worker"]) != "kept" {
		t.Fatalf("suspended frame execution state was cleared: frame=%#v outputs=%#v", workerFrame, first.rt.State.Outputs[workerFrame.Id])
	}
	states, exists := first.rt.getPromises(MainFrameId, []string{"workerResult"})
	if len(states) != 1 || !exists[0] || states[0].Status != PromisePending {
		t.Fatalf("suspended async frame did not keep Promise pending: %#v", states)
	}
	if len(workerFrame.Tasks) != 1 || workerFrame.Tasks[0].Request == nil || workerFrame.Tasks[0].Request.Target != "pause" {
		t.Fatalf("unexpected suspended tasks: %#v", workerFrame.Tasks)
	}
	pauseTaskId := workerFrame.Tasks[0].Id

	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "frame-local-suspend-thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			pauseTaskId: {"resume": objects.NewValue(true)},
		},
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if workerRuns.Load() != 1 {
		t.Fatalf("resume reran resolved worker: %d", workerRuns.Load())
	}
}

func TestGraphFailureKeepsOtherFrameSuspend(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "background"}, {Target: "foreground"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"background", "foreground"}}).
		AddFuncActor("background", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				sp.Suspend(map[string]*objects.Value{"background": objects.NewValue(true)})
			}
			return nil, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("foreground", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if !objects.ValueTo[bool](input["retry"]) {
				panic("foreground failed")
			}
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("foreground", nil).
		AddAsync("source", []string{"background"}).
		Build("failure-keeps-other-frame-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "failure-keeps-other-frame-suspend-thread"})
	if status := runStatus(first); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected first status: %q", status)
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
	if foregroundTask == nil || backgroundTask == nil {
		t.Fatalf("failure did not preserve other frame suspend: %#v", first.rt.Tasks())
	}
	backgroundFrame := first.rt.frameById(backgroundTask.FrameId)
	if backgroundFrame == nil || backgroundFrame.Status != StatusSuspended || len(backgroundFrame.Tasks) != 1 || backgroundFrame.Tasks[0].Id != backgroundTask.Id {
		t.Fatalf("unexpected suspended frame after graph failure: %#v", backgroundFrame)
	}

	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "failure-keeps-other-frame-suspend-thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			foregroundTask.Id: {"retry": objects.NewValue(true)},
		},
	})
	if status := runStatus(second); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected failure-resume status: %q", status)
	}
	backgroundFrame = second.rt.frameById(backgroundTask.FrameId)
	if backgroundFrame == nil || backgroundFrame.Status != StatusSuspended || len(backgroundFrame.Tasks) != 1 || backgroundFrame.Tasks[0].Id != backgroundTask.Id {
		t.Fatalf("failure resume lost suspended frame: %#v", backgroundFrame)
	}

	third := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "failure-keeps-other-frame-suspend-thread",
		CheckpointId: second.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			backgroundTask.Id: {"resume": objects.NewValue(true)},
		},
	})
	if status := runStatus(third); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected suspend-resume status: %q", status)
	}
}

func TestDockRouteAsUsesLastResolvedOutput(t *testing.T) {
	for _, async := range []bool{false, true} {
		t.Run(fmt.Sprintf("async=%v", async), func(t *testing.T) {
			var got string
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
			next("dock", []string{"final"}...)

			builder := (&Builder{}).
				AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
					return func(context.Context, map[string]*objects.Value) ([]Route, error) {
						return []Route{{Target: "dock", As: "result", Payload: map[string]*objects.Value{"input": objects.NewValue("payload")}}, {Target: "collect", Await: []string{"result"}}}, nil
					}
				})("", nil), optionsFor("source", &NodeOptions{Next: []string{"dock", "collect"}})).
				AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{"value": objects.NewValue("entry")}, nil
				}, optionsFor("dock", &NodeOptions{Dock: true})).
				AddFuncActor("final", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{"value": objects.NewValue("final")}, nil
				}, optionsFor("final", nil)).
				AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
					states, _ := GetSpirit(ctx).GetPromises([]string{"result"})
					promise := states[0]
					got = objects.ValueTo[string](promise.Result["value"])
					return nil, nil
				}, optionsFor("collect", nil)).
				SetEntry("source", nil).
				SetExit("collect", nil)
			if async {
				builder.AddAsync("source", []string{"dock"})
			}
			g, err := builder.Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			run := g.Launch(Config{})
			if status := runStatus(run); status != RuntimeStatusCompleted || got != "final" {
				t.Fatalf("unexpected dock result: status=%q value=%q", status, got)
			}
			for _, fr := range run.rt.frames() {
				if fr.Status != StatusCompleted || fr.Resolved != nil || fr.Backlog != nil || fr.Awaiting != nil || fr.Tasks != nil || fr.taskState.Load() != frameTaskEmpty || fr.Trigger.Payload != nil {
					t.Fatalf("completed frame retained execution state: %#v", fr)
				}
			}
			if len(run.rt.State.Mails) != 0 || len(run.rt.State.Outputs) != 0 || len(run.rt.State.Promises) != 0 || len(run.rt.State.Rack) != 0 || len(run.rt.State.Buffers) != 0 {
				t.Fatalf("completed run retained frame data: %#v", run.rt.State)
			}
		})
	}
}
