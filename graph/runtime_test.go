package graph

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestFailedCheckpointResumesWithoutInputOverride(t *testing.T) {
	var attempts atomic.Int32
	var resumedInput atomic.Value
	g, err := (&Builder{}).
		AddFuncActor("worker", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			resumedInput.Store(objects.ValueTo[string](input["value"]))
			if attempts.Add(1) == 1 {
				return nil, errors.New("temporary failure")
			}
			return nil, nil
		}, nil).
		SetEntry("worker", nil).
		SetExit("worker", nil).
		Build("failed-checkpoint-resume")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{
		Storer:   storer,
		ThreadId: "failed-checkpoint-thread",
		Input:    map[string]*objects.Value{"value": objects.NewValue("original")},
	})
	if status := runStatus(first); status != RuntimeStatusNodeFailed || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first run: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}

	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "failed-checkpoint-thread",
		CheckpointId: first.rt.CheckpointId,
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
	if attempts.Load() != 2 || resumedInput.Load() != "original" {
		t.Fatalf("failed task did not reuse original input: attempts=%d input=%#v", attempts.Load(), resumedInput.Load())
	}
}

func TestEmptyRouterBranchWithoutEndStillFails(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("stop", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, &NodeOptions{Next: []string{"stopRouter"}}).
		AddFuncRouter("stopRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) { return []Route{}, nil }
		})("", nil), &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("stop", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var eof Event
	var hasEnd bool
	g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EndEvent {
			hasEnd = true
		}
		if event.Name == EofEvent {
			eof = event
		}
	})
	if hasEnd {
		t.Fatal("empty branch should not execute END")
	}
	if got := objects.ValueTo[string](eof.Data["status"]); got != RuntimeStatusFailed {
		t.Fatalf("unexpected status: %q", got)
	}
	if got := objects.ValueTo[string](eof.Data["reason"]); got != "not end but no next node to run" {
		t.Fatalf("unexpected reason: %q", got)
	}
}

func TestEmptyRouterBranchDoesNotBlockParallelPathToEnd(t *testing.T) {
	var continued atomic.Bool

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
	next("_entry", []string{"stop", "continue"}...)
	next("continue", []string{"_exit"}...)
	next("next", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncRouter("stop", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) { return nil, nil }
		})("", nil), optionsFor("stop", &NodeOptions{Next: []string{"next"}})).
		AddFuncActor("continue", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			continued.Store(true)
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, optionsFor("continue", nil)).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("next", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		AddActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var eof Event
	var hasEnd bool
	g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EndEvent {
			hasEnd = true
		}
		if event.Name == EofEvent {
			eof = event
		}
	})
	if !continued.Load() || !hasEnd {
		t.Fatalf("parallel path did not finish: continued=%v hasEnd=%v", continued.Load(), hasEnd)
	}
	if got := objects.ValueTo[string](eof.Data["status"]); got != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", got)
	}
}

func TestInvalidRouterTargetStillFails(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncRouter("route", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "not-declared"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("route", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var eof Event
	g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			eof = event
		}
	})
	if got := objects.ValueTo[string](eof.Data["status"]); got != RuntimeStatusFailed {
		t.Fatalf("unexpected status: %q", got)
	}
	if got := objects.ValueTo[string](eof.Data["reason"]); got != "not end but no next node to run" {
		t.Fatalf("unexpected reason: %q", got)
	}
}

func TestSuspendedSyncChildStopsQuiescentAsyncAncestor(t *testing.T) {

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
	next("outer", []string{"inner"}...)

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "outer"}, {Target: "main"}}, nil
			}
		})("", nil), optionsFor("source", &NodeOptions{Next: []string{"outer", "main"}})).
		AddFuncActor("outer", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("outer", &NodeOptions{Dock: true})).
		AddFuncActor("inner", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				sp.Suspend(map[string]*objects.Value{"inner": objects.NewValue(true)})
			}
			return nil, nil
		}, optionsFor("inner", &NodeOptions{Dock: true})).
		AddFuncActor("main", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("main", nil)).
		SetEntry("source", nil).
		SetExit("main", nil).
		AddAsync("source", []string{"outer"}).
		Build("suspended-sync-child")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "suspended-sync-child-thread"})
	statusCh := make(chan string, 1)
	go func() { statusCh <- runStatus(first) }()
	select {
	case status := <-statusCh:
		if status != RuntimeStatusSuspended {
			t.Fatalf("unexpected first status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("quiescent async ancestor hid suspended child")
	}
	var innerTask *task
	for _, task := range first.rt.Tasks() {
		if task != nil && task.Request != nil && task.Request.Target == "inner" {
			innerTask = task
			break
		}
	}
	if innerTask == nil {
		t.Fatalf("missing suspended inner task: %#v", first.rt.Tasks())
	}

	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "suspended-sync-child-thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			innerTask.Id: {"resume": objects.NewValue(true)},
		},
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resumed status: %q", status)
	}
}

func TestGraphFailureReleasesDiscardedSuspendCache(t *testing.T) {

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
	next("source", []string{"fail", "pause"}...)
	next("fail", []string{"_exit"}...)
	next("pause", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("source", nil)).
		AddFuncActor("fail", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			panic("failed")
		}, optionsFor("fail", nil)).
		AddFuncActor("pause", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if err := sp.SetCache("value", objects.NewValue("cached")); err != nil {
				return nil, err
			}
			sp.Suspend(nil)
			return nil, nil
		}, optionsFor("pause", nil)).
		SetEntry("source", nil).
		AddActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("failure-releases-suspend-cache")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if len(run.rt.State.Buffers) != 0 {
		t.Fatalf("discarded suspend retained task cache: %#v", run.rt.State.Buffers)
	}
}

func TestNestedNodeErrorBubblesTaskIdAndResumesWithoutInput(t *testing.T) {
	var attempts atomic.Int32
	child, err := (&Builder{}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if attempts.Add(1) > 1 {
				return nil, nil
			}
			return nil, errors.New("child failed")
		}, nil).
		SetEntry("worker", nil).
		SetExit("worker", nil).
		Build("node-error-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	parent, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("node-error-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}
	storer := newMemoryTestStorer()
	readFailure := func(run *Run) (string, map[string]map[string]string, bool) {
		var status string
		tasks := make(map[string]map[string]string)
		var runtimeError bool
		_ = run.Range(func(event Event) {
			switch event.Name {
			case NodeErrEvent:
				for taskId, value := range event.Data {
					details := objects.ValueTo[map[string]*objects.Value](value)
					tasks[taskId] = map[string]string{
						"executor": objects.ValueTo[string](details["executor"]),
						"message":  objects.ValueTo[string](details["message"]),
					}
				}
			case ErrEvent:
				runtimeError = true
			case EofEvent:
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		return status, tasks, runtimeError
	}

	first := parent.Launch(Config{Storer: storer, ThreadId: "thread"})
	status, tasks, runtimeError := readFailure(first)
	if status != RuntimeStatusNodeFailed || runtimeError || len(tasks) != 1 || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected nested failure: status=%q runtimeError=%v tasks=%#v checkpoint=%q", status, runtimeError, tasks, first.rt.CheckpointId)
	}
	var childTaskId string
	for taskId, details := range tasks {
		if details["executor"] == "sub.worker" && details["message"] == "child failed" {
			childTaskId = taskId
		}
	}
	if childTaskId == "" {
		t.Fatalf("nested task id was not exposed: %#v", tasks)
	}
	second := parent.Launch(Config{
		Storer:       storer,
		ThreadId:     "thread",
		CheckpointId: first.rt.CheckpointId,
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("nested failure did not resume without input: %q", status)
	}
	if attempts.Load() != 2 {
		t.Fatalf("nested failed task was not retried once: %d", attempts.Load())
	}
}

func TestSubGraphRuntimeErrorBecomesParentNodeError(t *testing.T) {
	child, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "wait", Await: []string{"missing"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"wait"}}).
		AddFuncActor("wait", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("wait", nil).
		Build("runtime-error-child")
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}
	parent, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return child, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("runtime-error-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}

	run := parent.Launch(Config{})
	var status string
	var tasks = make(map[string]map[string]string)
	var runtimeError bool
	_ = run.Range(func(event Event) {
		switch event.Name {
		case NodeErrEvent:
			for taskId, value := range event.Data {
				details := objects.ValueTo[map[string]*objects.Value](value)
				tasks[taskId] = map[string]string{
					"executor": objects.ValueTo[string](details["executor"]),
					"message":  objects.ValueTo[string](details["message"]),
				}
			}
		case ErrEvent:
			runtimeError = true
		case EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusNodeFailed || runtimeError || len(tasks) != 1 {
		t.Fatalf("subruntime error escaped graph boundary: status=%q runtimeError=%v tasks=%#v", status, runtimeError, tasks)
	}
	failed := run.rt.mainFrame().Tasks[0]
	if failed.Response == nil || failed.Response.Code != taskSubGraphRuntimeFailedCode {
		t.Fatalf("unexpected graph task response: %#v", failed.Response)
	}
	if tasks[failed.Id]["executor"] != "sub" || tasks[failed.Id]["message"] != failed.Response.Err {
		t.Fatalf("subruntime error was not attached to graph task: tasks=%#v response=%#v", tasks, failed.Response)
	}
}
