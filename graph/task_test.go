package graph

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/objects"
)

func useMinimumTaskDuration(t *testing.T, duration time.Duration) {
	t.Helper()
	previous := minimumTaskDuration
	minimumTaskDuration = duration
	t.Cleanup(func() { minimumTaskDuration = previous })
}

func TestTaskDurationEnforcesMinimum(t *testing.T) {
	if got := taskDuration(0); got != 0 {
		t.Fatalf("zero task duration was limited: %s", got)
	}
	if got := taskDuration(time.Millisecond); got != 30*time.Second {
		t.Fatalf("short task duration was not raised: %s", got)
	}
	if got := taskDuration(time.Minute); got != time.Minute {
		t.Fatalf("long task duration changed: %s", got)
	}
}

func TestCommonEdgeCarriesSourceOutput(t *testing.T) {
	var sourceReceived bool
	var received bool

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
	next("source", []string{"target"}...)

	g, err := (&Builder{}).
		AddFuncActor("source", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sourceReceived = objects.ValueTo[string](input["launch"]) == "input"
			return map[string]*objects.Value{"value": objects.NewValue("source")}, nil
		}, optionsFor("source", nil)).
		AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			received = input["value"] != nil
			return map[string]*objects.Value{"result": objects.NewValue("target")}, nil
		}, optionsFor("target", nil)).
		SetEntry("source", nil).
		SetExit("target", nil).
		Build("common-edge-input")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var output map[string]*objects.Value
	status := ""
	_ = g.Launch(Config{Input: map[string]*objects.Value{"launch": objects.NewValue("input")}}).Range(func(event Event) {
		switch event.Name {
		case EndEvent:
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		case EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if !sourceReceived {
		t.Fatal("entry did not receive launch input")
	}
	if !received {
		t.Fatal("target did not receive predecessor output")
	}
	if objects.ValueTo[string](output["result"]) != "target" {
		t.Fatalf("unexpected end output: %#v", output)
	}
}

func TestExplicitKeymapMapsEdgeInput(t *testing.T) {
	for _, test := range []struct {
		name   string
		keymap map[string]string
		want   map[string]string
	}{
		{name: "nil whole source", keymap: nil, want: map[string]string{"first": "one", "second": "two"}},
		{name: "empty whole source", keymap: map[string]string{}, want: map[string]string{"first": "one", "second": "two"}},
		{name: "mapped fields", keymap: map[string]string{"first": "renamed"}, want: map[string]string{"renamed": "one", "second": "two"}},
		{name: "empty target drops field", keymap: map[string]string{"second": ""}, want: map[string]string{"first": "one"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var received map[string]string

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
			keymap := func(from, to string, mapping map[string]string) {
				options := ensureOptions(from)
				if options.Keymaps == nil {
					options.Keymaps = map[string]map[string]string{}
				}
				options.Keymaps[to] = mapping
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
			next("_entry", []string{"source", "trigger"}...)
			next("trigger", []string{"target"}...)
			keymap("source", "target", test.keymap)

			g, err := (&Builder{}).
				AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{
						"first":  objects.NewValue("one"),
						"second": objects.NewValue("two"),
					}, nil
				}, optionsFor("source", nil)).
				AddFuncActor("trigger", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return nil, nil
				}, optionsFor("trigger", nil)).
				AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
					received = make(map[string]string, len(input))
					for key, value := range input {
						received[key] = objects.ValueTo[string](value)
					}
					return nil, nil
				}, optionsFor("target", nil)).
				AddActor("_entry", nil, optionsFor("_entry", nil)).
				SetEntry("_entry", nil).
				SetExit("target", nil).
				Build("explicit-keymap")
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
				t.Fatalf("unexpected status: %q", status)
			}
			if len(received) != len(test.want) {
				t.Fatalf("unexpected input: %#v", received)
			}
			for key, want := range test.want {
				if received[key] != want {
					t.Fatalf("unexpected input: %#v", received)
				}
			}
		})
	}
}

func TestTaskEndDoesNotEmitShareEvent(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("produce", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("output")}, nil
		}, nil).
		SetEntry("produce", nil).
		SetExit("produce", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	var events []string
	g.Launch(Config{}).Range(func(event Event) {
		events = append(events, event.Name)
	})
	for _, name := range events {
		if name == ShareEvent {
			t.Fatalf("task output emitted ShareEvent: %#v", events)
		}
	}
}

func TestSuccessfulTaskEndHasNoError(t *testing.T) {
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
	var taskErr string
	var found bool
	g.Launch(Config{}).Range(func(event Event) {
		if event.Name == TaskEndEvent && objects.ValueTo[string](event.Meta["_executor"]) == "work" {
			found = true
			taskErr = objects.ValueTo[string](event.Data["err"])
		}
	})
	if !found || taskErr != "" {
		t.Fatalf("unexpected successful task error: found=%v err=%q", found, taskErr)
	}
}

func TestLaunchCancelsTimedOutNode(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	var canceled atomic.Bool
	g, err := (&Builder{}).
		AddFuncActor("slow", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-ctx.Done()
			canceled.Store(true)
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, nil).
		SetEntry("slow", nil).
		SetExit("slow", nil).
		Build()
	if err != nil {
		t.Fatalf("compile graph: %v", err)
	}

	eventPipe := g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 20 * time.Millisecond}}})
	var eof Event
	eventPipe.Range(func(e Event) {
		if e.Name == EofEvent {
			eof = e
		}
	})
	deadline := time.Now().Add(time.Second)
	for !canceled.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !canceled.Load() {
		t.Fatalf("expected timed out node context to be canceled")
	}
	if got := objects.ValueTo[string](eof.Data["status"]); got != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %s", got)
	}
	if got := objects.ValueTo[string](eof.Data["reason"]); got != "some nodes raise error" {
		t.Fatalf("unexpected reason: %q", got)
	}
}

func TestNodeMaxDurationOverridesRunTimeout(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	duration := 200 * time.Millisecond
	g, err := (&Builder{}).
		AddFuncActor("slow", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(80 * time.Millisecond):
				return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
			}
		}, &NodeOptions{Policy: &NodePolicy{MaxDuration: &duration}}).
		SetEntry("slow", nil).
		SetExit("slow", nil).
		Build()
	if err != nil {
		t.Fatalf("compile graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 20 * time.Millisecond}}})); status != RuntimeStatusCompleted {
		t.Fatalf("node duration did not replace the run duration: %q", status)
	}
}

func TestNodeZeroMaxDurationDisablesRunTimeout(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	unlimited := time.Duration(0)
	g, err := (&Builder{}).
		AddFuncActor("slow", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(80 * time.Millisecond):
				return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
			}
		}, &NodeOptions{Policy: &NodePolicy{MaxDuration: &unlimited}}).
		SetEntry("slow", nil).
		SetExit("slow", nil).
		Build()
	if err != nil {
		t.Fatalf("compile graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 20 * time.Millisecond}}})); status != RuntimeStatusCompleted {
		t.Fatalf("explicit zero node duration still timed out: %q", status)
	}
}

func TestTimedOutNodeCannotWriteRuntimeState(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	allowLateWrites := make(chan struct{})
	lateWritesDone := make(chan struct{})
	var setSharedErr, cargoErr, cacheErr, slotErr, postErr, immediateErr error
	g, err := (&Builder{}).
		AddFuncActor("slow", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			<-ctx.Done()
			immediateErr = sp.SetShared("immediate", objects.NewValue(true))
			<-allowLateWrites
			setSharedErr = sp.SetShared("late_set", objects.NewValue(true))
			cargoErr = sp.SetCargo("late", objects.NewValue(true))
			cacheErr = sp.SetCache("late", objects.NewValue(true))
			slotErr = sp.SetSlot("late", true)
			sp.EmitEvent("late", nil)
			postErr = sp.PostMail("", MainFrameId, Mail{Type: "late"})
			close(lateWritesDone)
			return nil, nil
		}, nil).
		SetEntry("slow", nil).
		SetExit("slow", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 20 * time.Millisecond}}})
	if status := runStatus(run); status != RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	close(allowLateWrites)
	select {
	case <-lateWritesDone:
	case <-time.After(time.Second):
		t.Fatal("timed out node did not finish late writes")
	}
	if setSharedErr != errTaskInactive || cargoErr != errTaskInactive || cacheErr != errTaskInactive || slotErr != errTaskInactive || postErr != errTaskInactive {
		t.Fatalf("late writes were not rejected: setShared=%v cargo=%v cache=%v slot=%v post=%v", setSharedErr, cargoErr, cacheErr, slotErr, postErr)
	}
	if immediateErr != errTaskInactive {
		t.Fatalf("write at timeout was not rejected: %v", immediateErr)
	}
	if _, exists := run.rt.Shared["immediate"]; exists {
		t.Fatal("timed out node wrote shared before the attempt ended")
	}
	if _, exists := run.rt.Shared["late_set"]; exists {
		t.Fatal("timed out node changed shared through SetShared")
	}
	if len(run.rt.State.Rack[MainFrameId]) != 0 || len(run.rt.State.Buffers) != 0 {
		t.Fatalf("timed out node changed local state: rack=%#v buffers=%#v", run.rt.State.Rack, run.rt.State.Buffers)
	}
	if slots, ok := run.rt.getSlot()[SlotName].(*objects.Map[string, any]); ok {
		if _, exists := slots.Value()["late"]; exists {
			t.Fatal("timed out node changed slot")
		}
	}
	for _, event := range run.History() {
		if event.Name == CustomEvent+"late" {
			t.Fatal("timed out node emitted a late event")
		}
	}
}

func TestSubGraphIsNotLimitedByParentNodeTimeout(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	sub, err := (&Builder{}).
		AddFuncActor("a", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			time.Sleep(20 * time.Millisecond)
			return map[string]*objects.Value{"a": objects.NewValue(true)}, nil
		}, &NodeOptions{Next: []string{"b"}}).
		AddFuncActor("b", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			time.Sleep(20 * time.Millisecond)
			return input, nil
		}, nil).
		SetEntry("a", nil).
		SetExit("b", nil).
		Build()
	if err != nil {
		t.Fatalf("compile subgraph: %v", err)
	}

	g, err := (&Builder{}).
		AddGraphActor("sub", func() (*Graph, error) { return sub, nil }, nil).
		SetEntry("sub", nil).
		SetExit("sub", nil).
		Build()
	if err != nil {
		t.Fatalf("compile graph: %v", err)
	}

	eventPipe := g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxDuration: 30 * time.Millisecond}}})
	var eof Event
	eventPipe.Range(func(e Event) {
		if e.Name == EofEvent {
			eof = e
		}
	})
	if got := objects.ValueTo[string](eof.Data["status"]); got != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %s", got)
	}
	if got := objects.ValueTo[string](eof.Data["reason"]); got != "" {
		t.Fatalf("unexpected reason: %q", got)
	}
}

func TestMaxParallelCountLimitsAcrossAsyncFrames(t *testing.T) {
	started := make(chan string, 2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	var active atomic.Int64
	var maximum atomic.Int64
	worker := func(name string) ActorFunc {
		return func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			current := active.Add(1)
			defer active.Add(-1)
			for observed := maximum.Load(); current > observed && !maximum.CompareAndSwap(observed, current); observed = maximum.Load() {
			}
			started <- name
			<-release
			return nil, nil
		}
	}
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "a"}, {Target: "b"}, {Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"a", "b", "_exit"}}).
		AddFuncActor("a", worker("a"), &NodeOptions{Dock: true}).
		AddFuncActor("b", worker("b"), &NodeOptions{Dock: true}).
		AddFuncActor("_exit", nil, nil).
		SetEntry("source", nil).
		SetExit("_exit", nil).
		AddAsync("source", []string{"a", "b"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxParallelCount: 1}}})
	status := make(chan string, 1)
	go func() { status <- runStatus(run) }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("async task did not start")
	}
	select {
	case name := <-started:
		t.Fatalf("second async task started without a permit: %s", name)
	case <-time.After(30 * time.Millisecond):
	}
	releaseOnce.Do(func() { close(release) })
	select {
	case got := <-status:
		if got != RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not complete")
	}
	if got := maximum.Load(); got != 1 {
		t.Fatalf("unexpected maximum concurrency: %d", got)
	}
}

func TestMaxParallelCountIsSharedWithSubGraph(t *testing.T) {
	var active atomic.Int64
	var maximum atomic.Int64
	track := func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for observed := maximum.Load(); current > observed && !maximum.CompareAndSwap(observed, current); observed = maximum.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		return nil, nil
	}
	sub, err := (&Builder{}).
		AddFuncActor("inner", track, nil).
		SetEntry("inner", nil).
		SetExit("inner", nil).
		Build("parallel-subgraph")
	if err != nil {
		t.Fatalf("build subgraph: %v", err)
	}

	g, err := (&Builder{}).
		AddGraphActor("aSub", func() (*Graph, error) { return sub, nil }, &NodeOptions{Next: []string{"_exit"}}).
		AddFuncActor("zOuter", track, &NodeOptions{Next: []string{"_exit"}}).
		AddActor("_exit", nil, nil).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"aSub", "zOuter"}}).
		SetEntry("_entry", nil).
		SetExit("_exit", nil).
		Build("parallel-parent")
	if err != nil {
		t.Fatalf("build parent graph: %v", err)
	}
	status := make(chan string, 1)
	go func() {
		status <- runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{MaxParallelCount: 1}}}))
	}()
	select {
	case got := <-status:
		if got != RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("subgraph deadlocked on shared permit")
	}
	if got := maximum.Load(); got != 1 {
		t.Fatalf("subgraph did not share outer permit budget: %d", got)
	}
}

func TestPermitQueueWaitDoesNotCountAgainstTaskTimeout(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	work := func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
		time.Sleep(40 * time.Millisecond)
		return nil, nil
	}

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
	next("_entry", []string{"a", "b"}...)
	next("a", []string{"_exit"}...)
	next("b", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncActor("a", work, optionsFor("a", nil)).
		AddFuncActor("b", work, optionsFor("b", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		AddActor("_exit", nil, nil).
		SetEntry("_entry", nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	status := runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{
		MaxParallelCount: 1,
		MaxDuration:      70 * time.Millisecond,
	}}}))
	if status != RuntimeStatusCompleted {
		t.Fatalf("permit wait consumed task timeout: %q", status)
	}
}

func TestTimedOutTaskReleasesPermitBeforeNodeReturns(t *testing.T) {
	useMinimumTaskDuration(t, time.Millisecond)
	canceled := make(chan struct{})
	linger := make(chan struct{})
	afterStarted := make(chan struct{})
	var cancelOnce sync.Once
	var lingerOnce sync.Once
	t.Cleanup(func() { lingerOnce.Do(func() { close(linger) }) })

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
	next("_entry", []string{"aSlow", "zAfter"}...)
	next("aSlow", []string{"_exit"}...)
	next("zAfter", []string{"_exit"}...)

	g, err := (&Builder{}).
		AddFuncActor("aSlow", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-ctx.Done()
			cancelOnce.Do(func() { close(canceled) })
			<-linger
			return nil, nil
		}, optionsFor("aSlow", nil)).
		AddFuncActor("zAfter", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(afterStarted)
			return nil, nil
		}, optionsFor("zAfter", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		AddActor("_exit", nil, nil).
		SetEntry("_entry", nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	status := make(chan string, 1)
	go func() {
		status <- runStatus(g.Launch(Config{SysConfig: SysConfig{ExecutionPolicy: &ExecutionPolicy{
			MaxParallelCount: 1,
			MaxDuration:      20 * time.Millisecond,
		}}}))
	}()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("slow task did not time out")
	}
	select {
	case <-afterStarted:
	case <-time.After(time.Second):
		t.Fatal("timed out task retained the permit")
	}
	select {
	case got := <-status:
		if got != RuntimeStatusNodeFailed {
			t.Fatalf("unexpected status: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not settle timed out task")
	}
}

func TestBuildTaskBodyOverwritesPayloadKeysByName(t *testing.T) {
	rt := &runtime{graph: &Graph{
		nodes: map[string]node{"target": {
			name: "target",
			kmaps: map[string]map[string]string{"source": {
				"a": "value",
				"b": "value",
			}},
		}},
	}}
	task := &task{
		Inputs: []inputEntry{{Source: "source", Payload: map[string]*objects.Value{
			"b": objects.NewValue("b"),
			"a": objects.NewValue("a"),
		}}},
		Request: &request{Target: "target"},
	}
	if err := rt.buildTaskBody(task); err != nil {
		t.Fatalf("build task body: %v", err)
	}
	if got := objects.ValueTo[string](task.Request.Input["value"]); got != "b" {
		t.Fatalf("unexpected value: %q", got)
	}
}
