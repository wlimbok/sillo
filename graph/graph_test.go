package graph

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func runStatus(run *Run) string {
	status := ""
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	return status
}

func TestRunSuspendSignalIsRetainedWhileTaskRuns(t *testing.T) {
	gateStarted := make(chan struct{})
	releaseGate := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	var nextRan atomic.Bool
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseGate) }) })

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
	next("gate", []string{"next"}...)

	g, err := (&Builder{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(gateStarted) })
			<-releaseGate
			return nil, nil
		}, optionsFor("gate", nil)).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			nextRan.Store(true)
			return nil, nil
		}, optionsFor("next", nil)).
		SetEntry("gate", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	statusCh := make(chan string, 1)
	var suspendSeen atomic.Bool
	go func() {
		var status string
		_ = run.Range(func(event Event) {
			switch event.Name {
			case SuspendEvent:
				suspendSeen.Store(true)
			case EofEvent:
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		statusCh <- status
	}()

	select {
	case <-gateStarted:
	case <-time.After(time.Second):
		t.Fatal("gate task did not start")
	}
	run.Suspend()
	run.Suspend()
	releaseOnce.Do(func() { close(releaseGate) })

	select {
	case status := <-statusCh:
		if status != RuntimeStatusSuspended {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not suspend")
	}
	if !suspendSeen.Load() {
		t.Fatal("suspend event was not emitted")
	}
	if nextRan.Load() {
		t.Fatal("next task ran after suspend request")
	}
}

func TestRunSuspendPausesActiveSubGraph(t *testing.T) {
	gateStarted := make(chan struct{})
	releaseGate := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	var nextRan atomic.Bool
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseGate) }) })

	sub, err := (&Builder{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(gateStarted) })
			<-releaseGate
			return nil, nil
		}, &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			nextRan.Store(true)
			return nil, nil
		}, nil).
		SetEntry("gate", nil).
		SetExit("next", nil).
		Build("run-suspend-subgraph")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}

	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build("run-suspend-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}

	storer := newMemoryTestStorer()
	run := g.Launch(Config{Storer: storer, ThreadId: "run-suspend-subgraph-thread"})
	statusCh := make(chan string, 1)
	go func() { statusCh <- runStatus(run) }()
	select {
	case <-gateStarted:
	case <-time.After(time.Second):
		t.Fatal("subgraph gate did not start")
	}
	run.Suspend()
	releaseOnce.Do(func() { close(releaseGate) })

	select {
	case status := <-statusCh:
		if status != RuntimeStatusSuspended {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not suspend through active subgraph")
	}
	if nextRan.Load() {
		t.Fatal("subgraph scheduled next task after run suspend")
	}
	resumed := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "run-suspend-subgraph-thread",
		CheckpointId: run.rt.CheckpointId,
	})
	if status := runStatus(resumed); status != RuntimeStatusCompleted {
		t.Fatalf("run-level suspended subgraph did not resume: %q", status)
	}
	if !nextRan.Load() {
		t.Fatal("resumed subgraph did not schedule next task")
	}
}

func TestLaunchCopiesPolicies(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	executionPolicy := &ExecutionPolicy{MaxParallelCount: 1, MaxDuration: time.Minute}
	checkpointPolicy := &CheckpointPolicy{StepInterval: 2, FailureMode: CheckpointStrict}
	run := g.Launch(Config{SysConfig: SysConfig{
		ExecutionPolicy:  executionPolicy,
		CheckpointPolicy: checkpointPolicy,
	}})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}

	sysCfg, _ := run.rt.slot.Load(SysName).(SysConfig)
	if sysCfg.ExecutionPolicy == executionPolicy || sysCfg.CheckpointPolicy == checkpointPolicy {
		t.Fatal("Launch retained caller-owned policy pointers")
	}
	if *sysCfg.ExecutionPolicy != *executionPolicy || *sysCfg.CheckpointPolicy != *checkpointPolicy {
		t.Fatalf("Launch changed policy values: %#v", sysCfg)
	}
}

func TestForwardedEventKeepsNestedTrigger(t *testing.T) {
	inner, err := (&Builder{}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build("trigger-inner")
	if err != nil {
		t.Fatalf("build inner: %v", err)
	}
	mid, err := (&Builder{}).
		AddGraphActor("inner", func() (*Graph, error) { return inner, nil }, nil).
		SetEntry("inner", nil).
		SetExit("inner", nil).
		Build("trigger-mid")
	if err != nil {
		t.Fatalf("build mid: %v", err)
	}
	outer, err := (&Builder{}).
		AddGraphActor("mid", func() (*Graph, error) { return mid, nil }, nil).
		SetEntry("mid", nil).
		SetExit("mid", nil).
		Build("trigger-outer")
	if err != nil {
		t.Fatalf("build outer: %v", err)
	}
	var nested, second, outerEnd bool
	if err := outer.Launch(Config{}).Range(func(event Event) {
		trigger := objects.ValueTo[string](event.Meta["_trigger"])
		if trigger == "mid.inner" {
			nested = true
		}
		if trigger == "mid" {
			second = true
		}
		if event.Name == EndEvent && event.Meta["_trigger"] == nil {
			outerEnd = true
		}
	}); err != nil {
		t.Fatalf("run: %v", err)
	}
	if !nested || !second || !outerEnd {
		t.Fatalf("nested trigger was collapsed: nested=%t second=%t outerEnd=%t", nested, second, outerEnd)
	}
}
