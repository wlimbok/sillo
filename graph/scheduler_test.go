package graph

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestSelfDockUsesAsyncBookToChooseChildOrReentry(t *testing.T) {
	for _, tt := range []struct {
		name       string
		async      bool
		childFrame bool
	}{
		{name: "reentry", childFrame: false},
		{name: "async child", async: true, childFrame: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var routed atomic.Bool
			var calls atomic.Int64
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
			next("kick", []string{"dock"}...)

			builder := (&Builder{}).
				AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return nil, nil
				}, optionsFor("kick", nil)).
				AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					calls.Add(1)
					return nil, nil
				}, optionsFor("dock", &NodeOptions{Dock: true, Next: []string{"dockRouter"}})).
				AddFuncRouter("dockRouter", (func(_ string, _ map[string][]Route) RouterFunc {
					return func(context.Context, map[string]*objects.Value) ([]Route, error) {
						if routed.Swap(true) {
							return nil, nil
						}
						return []Route{{Target: "dock"}}, nil
					}
				})("", nil), optionsFor("dock", &NodeOptions{Next: []string{"dock"}})).
				SetEntry("kick", nil).
				SetExit("kick", nil)

			if tt.async {
				builder.AddAsync("dockRouter", []string{"dock"})
			}
			g, err := builder.Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}

			run := g.Launch(Config{})
			var status string
			_ = run.Range(func(event Event) {
				if event.Name == EofEvent {
					status = objects.ValueTo[string](event.Data["status"])
				}
			})
			if status != RuntimeStatusCompleted || calls.Load() != 2 {
				t.Fatalf("unexpected run: status=%q calls=%d", status, calls.Load())
			}
			if got := run.rt.frameById("f0/0/0") != nil; got != tt.childFrame {
				t.Fatalf("unexpected self-dock child frame: got=%v want=%v", got, tt.childFrame)
			}
		})
	}
}

func TestThinMainIslandRunsAsyncDockAndEnds(t *testing.T) {
	var flowRan atomic.Bool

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
	next("_entry", []string{"flow"}...)

	g, err := (&Builder{}).
		AddFuncActor("flow", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			flowRan.Store(true)
			return nil, nil
		}, optionsFor("flow", &NodeOptions{Dock: true})).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		AddAsync("_entry", []string{"flow"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if _, exist := g.islands[START].nodes["flow"]; exist {
		t.Fatal("dock flow leaked into thin main island")
	}

	var status string
	_ = g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || !flowRan.Load() {
		t.Fatalf("unexpected run: status=%q flow=%v", status, flowRan.Load())
	}
}

func TestDockTriggerDoesNotWaitForOtherStaticSources(t *testing.T) {
	var dockInputs []string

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
	next("a", []string{"dock"}...)
	next("b", []string{"dock"}...)
	keymap("a", "dock", map[string]string{"source": "source"})
	keymap("b", "dock", map[string]string{"source": "source"})

	g, err := (&Builder{}).
		AddFuncActor("a", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue("a")}, nil
		}, optionsFor("a", nil)).
		AddFuncActor("b", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue("b")}, nil
		}, optionsFor("b", nil)).
		AddFuncActor("dock", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			dockInputs = append(dockInputs, objects.ValueTo[string](input["source"]))
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		SetEntry("a", nil).
		SetExit("a", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	g.Launch(Config{}).Range(func(Event) {})
	if len(dockInputs) != 1 || dockInputs[0] != "a" {
		t.Fatalf("dock should run from trigger payload only: %#v", dockInputs)
	}
}

func TestResolvedConditionOnlyStaticSourceFeedsOrdinaryNode(t *testing.T) {
	for _, tt := range []struct {
		name       string
		addKeymap  bool
		inputField string
		expected   string
	}{
		{name: "edge", inputField: "prepared"},
		{name: "keymap", addKeymap: true, inputField: "mapped", expected: "ok"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var targetPrepared string
			prepRouterOptions := &NodeOptions{Next: []string{"go", "target"}}
			if tt.addKeymap {
				prepRouterOptions.Keymaps = map[string]map[string]string{"target": {"prepared": "mapped"}}
			}
			b := (&Builder{}).
				AddFuncActor("prep", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{"prepared": objects.NewValue("ok")}, nil
				}, &NodeOptions{Next: []string{"prepRouter"}}).
				AddFuncRouter("prepRouter", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					return []Route{{Target: "go"}}, nil
				}, prepRouterOptions).
				AddFuncActor("go", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{"go": objects.NewValue(true)}, nil
				}, &NodeOptions{Next: []string{"goRouter"}}).
				AddFuncRouter("goRouter", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					return []Route{{Target: "target"}}, nil
				}, &NodeOptions{Next: []string{"target"}}).
				AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
					targetPrepared = objects.ValueTo[string](input[tt.inputField])
					return nil, nil
				}, nil).
				SetEntry("prep", nil).
				SetExit("target", nil)
			g, err := b.Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			g.Launch(Config{}).Range(func(Event) {})
			if targetPrepared != tt.expected {
				t.Fatalf("unexpected condition-only static source input: got %q want %q", targetPrepared, tt.expected)
			}
		})
	}
}

func TestResolvedCommonEdgeSourceFeedsOrdinaryNodeReentry(t *testing.T) {
	var routed atomic.Bool
	var targetPrepared []string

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
	next("prep", []string{"target"}...)

	g, err := (&Builder{}).
		AddFuncActor("prep", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"prepared": objects.NewValue("ok")}, nil
		}, optionsFor("prep", nil)).
		AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			targetPrepared = append(targetPrepared, objects.ValueTo[string](input["prepared"]))
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, optionsFor("target", &NodeOptions{Next: []string{"targetRouter"}})).
		AddFuncRouter("targetRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				if routed.Swap(true) {
					return nil, nil
				}
				return []Route{{Target: "target", Payload: map[string]*objects.Value{"again": objects.NewValue(true)}}}, nil
			}
		})("", nil), optionsFor("target", &NodeOptions{Next: []string{"target"}})).
		SetEntry("prep", nil).
		SetExit("target", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	g.Launch(Config{}).Range(func(Event) {})
	if len(targetPrepared) != 2 || targetPrepared[0] != "ok" || targetPrepared[1] != "ok" {
		t.Fatalf("ordinary reentry should include resolved common edge source: %#v", targetPrepared)
	}
}

func TestDockReentryKeepsSameIslandDependencies(t *testing.T) {
	var routed atomic.Bool
	var expanded atomic.Bool
	var preparedInputs []string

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
	next("a", []string{"dock"}...)
	keymap("prep", "dock", map[string]string{"prepared": "prepared"})

	g, err := (&Builder{}).
		AddFuncActor("a", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue("a")}, nil
		}, optionsFor("a", nil)).
		AddFuncActor("dock", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if input["prepared"] != nil {
				preparedInputs = append(preparedInputs, objects.ValueTo[string](input["prepared"]))
			}
			return map[string]*objects.Value{"dock": objects.NewValue(true)}, nil
		}, optionsFor("dock", &NodeOptions{Dock: true, Next: []string{"dockRouter"}})).
		AddFuncRouter("dockRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				if expanded.Swap(true) {
					return nil, nil
				}
				return []Route{{Target: "prep"}, {Target: "again"}}, nil
			}
		})("", nil), optionsFor("dock", &NodeOptions{Next: []string{"prep", "again"}})).
		AddFuncActor("prep", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"prepared": objects.NewValue("ok")}, nil
		}, optionsFor("prep", nil)).
		AddFuncActor("again", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"again": objects.NewValue(true)}, nil
		}, optionsFor("again", &NodeOptions{Next: []string{"againRouter"}})).
		AddFuncRouter("againRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				if routed.Swap(true) {
					return nil, nil
				}
				return []Route{{Target: "dock", Payload: map[string]*objects.Value{"again": objects.NewValue(true)}}}, nil
			}
		})("", nil), optionsFor("again", &NodeOptions{Next: []string{"dock"}})).
		SetEntry("a", nil).
		SetExit("a", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	g.Launch(Config{}).Range(func(Event) {})
	if len(preparedInputs) != 1 || preparedInputs[0] != "ok" {
		t.Fatalf("dock reentry should include same-island dependency: %#v", preparedInputs)
	}
}

func TestDockReentryRespectsTriggerDependencyType(t *testing.T) {
	for _, test := range []struct {
		name        string
		conditional bool
		want        []string
	}{
		{name: "common trigger is supplemented", want: []string{"trigger", "trigger"}},
		{name: "condition-only trigger is not supplemented", conditional: true, want: []string{"trigger", ""}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var dockInputs []string
			var reentered atomic.Bool
			builder := &Builder{}
			if test.conditional {
				builder.AddFuncRouter("source", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					return []Route{{Target: "dock", Payload: map[string]*objects.Value{"seed": objects.NewValue("trigger")}}, {Target: "_exit"}}, nil
				}, &NodeOptions{Next: []string{"dock", "_exit"}})
			} else {
				builder.AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return map[string]*objects.Value{"seed": objects.NewValue("trigger")}, nil
				}, &NodeOptions{Next: []string{"dock", "_exit"}})
			}
			graph, err := builder.
				AddFuncActor("dock", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
					dockInputs = append(dockInputs, objects.ValueTo[string](input["seed"]))
					return nil, nil
				}, &NodeOptions{Dock: true, Next: []string{"loop"}}).
				AddFuncRouter("loop", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					if reentered.Swap(true) {
						return nil, nil
					}
					return []Route{{Target: "dock", Payload: map[string]*objects.Value{"step": objects.NewValue(2)}}}, nil
				}, &NodeOptions{Next: []string{"dock"}}).
				AddFuncActor("_exit", nil, nil).
				SetEntry("source", nil).
				SetExit("_exit", nil).
				Build()
			if err != nil {
				t.Fatalf("build dock reentry graph: %v", err)
			}
			if status := runStatus(graph.Launch(Config{})); status != RuntimeStatusCompleted {
				t.Fatalf("dock reentry status: %q", status)
			}
			if !slices.Equal(dockInputs, test.want) {
				t.Fatalf("unexpected dock inputs: got=%#v want=%#v", dockInputs, test.want)
			}
		})
	}
}

func TestAsyncChildDoesNotBlockMainMailTake(t *testing.T) {
	childStarted := make(chan struct{})
	releaseChild := make(chan struct{})
	mailHandled := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	var mailOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseChild) }) })

	g, err := (&Builder{}).
		AddFuncRouter("kick", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "asyncDock"}, {Target: "handleMail"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"asyncDock", "handleMail"}}).
		AddFuncActor("asyncDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(childStarted) })
			<-releaseChild
			return nil, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("handleMail", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			mails := GetSpirit(ctx).TakeMails([]string{"message"}, true)
			if len(mails) != 1 {
				panic("missing mail")
			}
			mailOnce.Do(func() { close(mailHandled) })
			return nil, nil
		}, &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("kick", nil).
		AddAsync("kick", []string{"asyncDock"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	var idleSeen atomic.Bool
	statusCh := make(chan string, 1)
	go func() {
		var status string
		_ = run.Range(func(event Event) {
			switch event.Name {
			case IdleEvent:
				idleSeen.Store(true)
			case EofEvent:
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		statusCh <- status
	}()

	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("async child did not start")
	}
	if err := run.Post("", MainFrameId, Mail{Type: "message"}); err != nil {
		t.Fatalf("post mail: %v", err)
	}
	select {
	case <-mailHandled:
	case <-time.After(time.Second):
		t.Fatal("main did not take mail while async child was active")
	}
	if idleSeen.Load() {
		t.Fatal("runtime idled before async child completed")
	}

	releaseOnce.Do(func() { close(releaseChild) })
	select {
	case status := <-statusCh:
		if status != RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not finish after async child completed")
	}
}

func TestEndWaitsForAsyncChildCompletion(t *testing.T) {
	childStarted := make(chan struct{})
	releaseChild := make(chan struct{})
	endSeen := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	var endOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseChild) }) })

	g, err := (&Builder{}).
		AddFuncRouter("kick", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "asyncDock"}, {Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"asyncDock", "_exit"}}).
		AddFuncActor("asyncDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(childStarted) })
			<-releaseChild
			return nil, nil
		}, &NodeOptions{Dock: true}).
		SetEntry("kick", nil).
		AddAsync("kick", []string{"asyncDock"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	statusCh := make(chan string, 1)
	go func() {
		var status string
		_ = run.Range(func(event Event) {
			switch event.Name {
			case EndEvent:
				endOnce.Do(func() { close(endSeen) })
			case EofEvent:
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		statusCh <- status
	}()

	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("async child did not start")
	}
	select {
	case <-endSeen:
		t.Fatal("END executed before async child completed")
	case <-time.After(50 * time.Millisecond):
	}

	releaseOnce.Do(func() { close(releaseChild) })
	select {
	case <-endSeen:
	case <-time.After(time.Second):
		t.Fatal("END did not execute after async child completed")
	}
	select {
	case status := <-statusCh:
		if status != RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not complete")
	}
}

func TestEndWaitsForReadyTargetSortedBeforeIt(t *testing.T) {
	var mu sync.Mutex
	var order []string
	record := func(name string) {
		mu.Lock()
		order = append(order, name)
		mu.Unlock()
	}
	g, err := (&Builder{}).
		AddFuncActor("Exit", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			record("Exit")
			return nil, nil
		}, &NodeOptions{Next: []string{"Side"}}).
		AddFuncActor("Side", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			record("Side")
			return nil, nil
		}, &NodeOptions{Next: []string{"Tail"}}).
		AddFuncActor("Tail", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			record("Tail")
			return nil, nil
		}, nil).
		SetEntry("Exit", nil).
		SetExit("Exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	var status, reason string
	if err := run.Range(func(event Event) {
		switch event.Name {
		case EndEvent:
			record("END")
		case EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
			reason = objects.ValueTo[string](event.Data["reason"])
		}
	}); err != nil {
		t.Fatalf("range: %v", err)
	}
	if status != RuntimeStatusCompleted || !reflect.DeepEqual(order, []string{"Exit", "Side", "Tail", "END"}) {
		t.Fatalf("status %q reason %q order %v", status, reason, order)
	}
}

func TestDriveWaitsForAsyncTaskCompletionNotification(t *testing.T) {
	childStarted := make(chan struct{})
	releaseChild := make(chan struct{})
	var startOnce sync.Once
	var releaseOnce sync.Once
	t.Cleanup(func() { releaseOnce.Do(func() { close(releaseChild) }) })

	g, err := (&Builder{}).
		AddFuncRouter("kick", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "asyncDock"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"asyncDock", "_exit"}}).
		AddFuncActor("asyncDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			startOnce.Do(func() { close(childStarted) })
			<-releaseChild
			return nil, nil
		}, &NodeOptions{Dock: true}).
		SetEntry("kick", nil).
		AddAsync("kick", []string{"asyncDock"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	statusCh := make(chan string, 1)
	go func() {
		var status string
		_ = run.Range(func(event Event) {
			if event.Name == EofEvent {
				status = objects.ValueTo[string](event.Data["status"])
			}
		})
		statusCh <- status
	}()

	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("async child did not start")
	}
	run.rt.rwLock.RLock()
	before := run.rt.StepCount
	run.rt.rwLock.RUnlock()
	time.Sleep(50 * time.Millisecond)
	run.rt.rwLock.RLock()
	after := run.rt.StepCount
	run.rt.rwLock.RUnlock()
	if after > before+2 {
		t.Fatalf("drive busy-looped while waiting for async child: before=%d after=%d", before, after)
	}

	releaseOnce.Do(func() { close(releaseChild) })
	select {
	case status := <-statusCh:
		if status != RuntimeStatusFailed {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("runtime did not wake after async child completed")
	}
}

func TestAsyncFailureDoesNotWaitForUnrelatedActiveFrame(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	failureObserved := make(chan struct{})
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "failing", As: "failedResult"},
					{Target: "slow"},
					{Target: "collect", Await: []string{"failedResult"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"failing", "slow", "collect"}}).
		AddFuncActor("failing", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-slowStarted
			panic("fast failure")
		}, &NodeOptions{Dock: true}).
		AddFuncActor("slow", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(slowStarted)
			<-releaseSlow
			return nil, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"failedResult"})
			promise := states[0]
			if promise.Status == PromiseFailed {
				close(failureObserved)
			}
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		AddAsync("source", []string{"failing", "slow"}).
		Build("async-failure-scoped-wait")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	statusCh := make(chan string, 1)
	go func() { statusCh <- runStatus(g.Launch(Config{})) }()
	select {
	case <-failureObserved:
	case <-time.After(time.Second):
		close(releaseSlow)
		<-statusCh
		t.Fatal("failed Promise waited for unrelated active frame")
	}
	select {
	case status := <-statusCh:
		close(releaseSlow)
		t.Fatalf("graph ended before unrelated async frame: %q", status)
	default:
	}
	close(releaseSlow)
	select {
	case status := <-statusCh:
		if status != RuntimeStatusCompleted {
			t.Fatalf("unexpected final status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("graph did not finish after unrelated async frame completed")
	}
}

func TestAsyncFailureCancelsOnlyFailedScope(t *testing.T) {
	scopeStarted := make(chan struct{})
	scopeCanceled := make(chan error, 1)
	lateWrite := make(chan error, 1)
	unrelatedStarted := make(chan struct{})
	releaseUnrelated := make(chan struct{})
	unrelatedDone := make(chan error, 1)
	failureObserved := make(chan struct{})

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "outer", As: "outerResult"},
					{Target: "unrelated"},
					{Target: "collect", Await: []string{"outerResult"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"outer", "unrelated", "collect"}}).
		AddFuncRouter("outer", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "slow"}, {Target: "failing"}}, nil
			}
		})("", nil), &NodeOptions{Dock: true, Next: []string{"slow", "failing"}}).
		AddFuncActor("slow", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(scopeStarted)
			<-ctx.Done()
			scopeCanceled <- ctx.Err()
			lateWrite <- GetSpirit(ctx).SetShared("late", objects.NewValue(true))
			return nil, ctx.Err()
		}, &NodeOptions{Dock: true}).
		AddFuncActor("failing", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-scopeStarted
			return nil, fmt.Errorf("outer failed")
		}, nil).
		AddFuncActor("unrelated", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(unrelatedStarted)
			select {
			case <-ctx.Done():
				unrelatedDone <- ctx.Err()
				return nil, ctx.Err()
			case <-releaseUnrelated:
				unrelatedDone <- nil
				return nil, nil
			}
		}, &NodeOptions{Dock: true}).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"outerResult"})
			promise := states[0]
			if promise.Status == PromiseFailed {
				close(failureObserved)
			}
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		AddAsync("source", []string{"outer", "unrelated"}).
		AddAsync("outer", []string{"slow"}).
		Build("async-failure-cancel-scope")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	statusCh := make(chan string, 1)
	go func() { statusCh <- runStatus(g.Launch(Config{})) }()
	select {
	case <-unrelatedStarted:
	case <-time.After(time.Second):
		t.Fatal("unrelated async frame did not start")
	}
	select {
	case <-failureObserved:
	case <-time.After(time.Second):
		close(releaseUnrelated)
		<-statusCh
		t.Fatal("failed async Promise did not settle")
	}
	select {
	case err := <-scopeCanceled:
		if err != context.Canceled {
			t.Fatalf("unexpected failed scope cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("active task in failed scope did not receive cancellation")
	}
	if err := <-lateWrite; err != errTaskInactive {
		t.Fatalf("canceled scope accepted late Spirit write: %v", err)
	}
	select {
	case err := <-unrelatedDone:
		t.Fatalf("unrelated async frame was canceled: %v", err)
	default:
	}
	close(releaseUnrelated)
	if status := <-statusCh; status != RuntimeStatusCompleted {
		t.Fatalf("unexpected final status: %q", status)
	}
	if err := <-unrelatedDone; err != nil {
		t.Fatalf("unrelated async frame did not complete normally: %v", err)
	}
}

func TestAsyncFailureCancellationReachesSubRuntime(t *testing.T) {
	nestedStarted := make(chan struct{})
	nestedCanceled := make(chan error, 1)
	child, err := (&Builder{}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			close(nestedStarted)
			<-ctx.Done()
			nestedCanceled <- ctx.Err()
			return nil, ctx.Err()
		}, nil).
		SetEntry("wait", nil).
		SetExit("wait", nil).
		Build()
	if err != nil {
		t.Fatalf("build child graph: %v", err)
	}

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "outer", As: "outerResult"}, {Target: "collect", Await: []string{"outerResult"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"outer", "collect"}}).
		AddFuncRouter("outer", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "nested"}, {Target: "failing"}}, nil
			}
		})("", nil), &NodeOptions{Dock: true, Next: []string{"nested", "failing"}}).
		AddGraphActor("nested", func() (*Graph, error) { return child, nil }, &NodeOptions{Dock: true}).
		AddFuncActor("failing", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-nestedStarted
			return nil, fmt.Errorf("outer failed")
		}, nil).
		AddFuncActor("collect", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		AddAsync("source", []string{"outer"}).
		AddAsync("outer", []string{"nested"}).
		Build("async-failure-cancel-subruntime")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected final status: %q", status)
	}
	select {
	case err := <-nestedCanceled:
		if err != context.Canceled {
			t.Fatalf("unexpected nested cancellation: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("failed async scope did not cancel nested runtime")
	}
}

func TestAsyncFailureWaitScopeUpgradesOnlyWhenRequired(t *testing.T) {
	main := &frame{Id: MainFrameId}
	failedBoundary := &frame{Id: "f0/0", ParentId: MainFrameId, Async: true}
	failedChild := &frame{Id: "f0/0/0", ParentId: failedBoundary.Id}
	unrelated := &frame{Id: "f0/1", ParentId: MainFrameId, Async: true}
	failedChild.taskState.Store(int32(frameTaskActive))
	unrelated.taskState.Store(int32(frameTaskActive))
	rt := &runtime{vessel: vessel{State: &state{
		Frames: []*frame{main, failedBoundary, failedChild, unrelated},
		FramePos: map[string]int{
			MainFrameId: 0, failedBoundary.Id: 1, failedChild.Id: 2, unrelated.Id: 3,
		},
	}}}
	localFailure := &task{FrameId: failedBoundary.Id}
	if !rt.shouldWait([]*task{localFailure}, false) {
		t.Fatal("async failure did not wait for active descendant")
	}
	failedChild.taskState.Store(int32(frameTaskEmpty))
	if rt.shouldWait([]*task{localFailure}, false) {
		t.Fatal("async failure waited for unrelated active frame")
	}
	if !rt.shouldWait([]*task{{FrameId: MainFrameId}}, false) {
		t.Fatal("graph-level failure did not use global wait")
	}
	if !rt.shouldWait(nil, true) {
		t.Fatal("pause did not use global wait")
	}
}

func TestSynchronousDescendantFailureStopsAtAsyncBoundary(t *testing.T) {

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
	next("worker", []string{"nested"}...)

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "workerResult"}, {Target: "finish", Await: []string{"workerResult"}}}, nil
			}
		})("", nil), optionsFor("source", &NodeOptions{Next: []string{"worker", "finish"}})).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("worker", &NodeOptions{Dock: true})).
		AddFuncActor("nested", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			panic("nested failed")
		}, optionsFor("nested", &NodeOptions{Dock: true})).
		AddFuncActor("finish", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("finish", nil)).
		SetEntry("source", nil).
		SetExit("finish", nil).
		AddAsync("source", []string{"worker"}).
		Build("async-sync-descendant-failure")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("synchronous descendant failure escaped async boundary: %q", status)
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	worker := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Dock == "worker" })
	nested := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Dock == "nested" })
	if worker < 0 || frames[worker].Status != StatusFailed || !strings.Contains(frames[worker].Error, "nested failed") {
		t.Fatalf("async boundary did not capture descendant failure: %#v", frames)
	}
	if nested < 0 || frames[nested].Status != StatusFailed || !strings.Contains(frames[nested].Error, frames[worker].Id) {
		t.Fatalf("failed async subtree was not closed: %#v", frames)
	}
}

func TestNestedAsyncFailureDoesNotFailOuterAsyncFrame(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "outer", As: "outerResult"}, {Target: "finish", Await: []string{"outerResult"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"outer", "finish"}}).
		AddFuncRouter("outer", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "inner", As: "innerResult"}}, nil
			}
		})("", nil), &NodeOptions{Dock: true, Next: []string{"inner"}}).
		AddFuncActor("inner", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			panic("inner failed")
		}, &NodeOptions{Dock: true}).
		AddFuncActor("finish", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("finish", nil).
		AddAsync("source", []string{"outer"}).
		AddAsync("outer", []string{"inner"}).
		Build("nested-async-failure")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("nested async failure stopped graph: %q", status)
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	outer := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Dock == "outer" })
	inner := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Dock == "inner" })
	if outer < 0 || frames[outer].Status != StatusCompleted || frames[outer].Error != "" {
		t.Fatalf("outer async frame was failed by nested async: %#v", frames)
	}
	if inner < 0 || frames[inner].Status != StatusFailed || !strings.Contains(frames[inner].Error, "inner failed") {
		t.Fatalf("nested async failure was not isolated: %#v", frames)
	}
}

func TestNestedAsyncFailuresSettleNearestBoundaryFirst(t *testing.T) {
	main := &frame{Id: MainFrameId, Dock: START, Status: StatusRunning}
	outer := &frame{
		Id: "f0/0", ParentId: MainFrameId, Path: []int{0}, Async: true, Status: StatusRunning,
		Trigger:  command{Route: Route{As: "outerResult", Payload: map[string]*objects.Value{"input": objects.NewValue("outer")}}, PromiseId: "outer-promise"},
		Resolved: []string{"outerNode"},
	}
	inner := &frame{
		Id: "f0/0/0", ParentId: outer.Id, Path: []int{0, 0}, Async: true, Status: StatusRunning,
		Trigger:  command{Route: Route{As: "innerResult", Payload: map[string]*objects.Value{"input": objects.NewValue("inner")}}, PromiseId: "inner-promise"},
		Resolved: []string{"innerNode"},
	}
	leafTask := &task{Id: "leaf-task", FrameId: "f0/0/0/0", Request: &request{Target: "queued"}, Response: &response{Code: taskSuspendedCode}}
	leaf := &frame{
		Id: "f0/0/0/0", ParentId: inner.Id, Path: []int{0, 0, 0}, Status: StatusSuspended,
		Trigger:  command{Route: Route{As: "leafResult", Payload: map[string]*objects.Value{"input": objects.NewValue("leaf")}}},
		Resolved: []string{"leafNode"}, Backlog: map[string][]command{"queued": nil}, Awaiting: []string{"f0/0/0/0/0"}, Tasks: []*task{leafTask},
	}
	leaf.taskState.Store(int32(frameTaskReady))
	rt := &runtime{vessel: vessel{State: &state{
		Mails: map[string][]Mail{
			outer.Id: {{Type: "outer"}}, inner.Id: {{Type: "inner"}}, leaf.Id: {{Type: "leaf"}},
		},
		Frames: []*frame{main, outer, inner, leaf},
		FramePos: map[string]int{
			MainFrameId: 0, outer.Id: 1, inner.Id: 2, leaf.Id: 3,
		},
		Outputs: map[string]map[string]map[string]*objects.Value{
			outer.Id: {"outerNode": {"value": objects.NewValue("outer")}},
			inner.Id: {"innerNode": {"value": objects.NewValue("inner")}},
			leaf.Id:  {"leafNode": {"value": objects.NewValue("leaf")}},
		},
		Promises: map[string]map[string]PromiseState{
			MainFrameId: {"outerResult": {Id: "outer-promise", Status: PromisePending}},
			outer.Id:    {"innerResult": {Id: "inner-promise", Status: PromisePending}},
			inner.Id:    {"leafResult": {Id: "leaf-promise", Status: PromisePending}},
		},
		Rack: map[string]map[string]*objects.Value{
			outer.Id: {"value": objects.NewValue("outer")},
			inner.Id: {"value": objects.NewValue("inner")},
			leaf.Id:  {"value": objects.NewValue("leaf")},
		},
		Buffers: map[string]map[string]map[string]*objects.Value{
			leaf.Id: {
				leafTask.Id: {"value": objects.NewValue("leaf")},
			},
			outer.Id: {
				"outer-failure": {"mails": objects.NewValue([]Mail{{Type: "message"}})},
			},
		},
	}}}
	outerFailure := &task{
		Id:       "outer-failure",
		FrameId:  outer.Id,
		Request:  &request{Target: "outerNode"},
		Response: &response{Code: taskFailedCode, Err: "outer failed"},
	}
	innerFailure := &task{
		FrameId:  inner.Id,
		Request:  &request{Target: "innerNode"},
		Response: &response{Code: taskFailedCode, Err: "inner failed"},
	}

	if global := rt.settleAsyncFailures([]*task{outerFailure, innerFailure}); len(global) != 0 {
		t.Fatalf("nested async failures escaped to graph: %#v", global)
	}
	if !strings.Contains(outer.Error, "outer failed") || !strings.Contains(inner.Error, "inner failed") {
		t.Fatalf("nested boundaries lost their own failures: outer=%q inner=%q", outer.Error, inner.Error)
	}
	if want := fmt.Sprintf("async ancestor frame %s failed", inner.Id); leaf.Status != StatusFailed || leaf.Error != want {
		t.Fatalf("suspended descendant kept the wrong failure boundary: status=%d error=%q want=%q", leaf.Status, leaf.Error, want)
	}
	if promise := rt.State.Promises[MainFrameId]["outerResult"]; promise.Status != PromiseFailed || !strings.Contains(promise.Error, "outer failed") {
		t.Fatalf("outer Promise was not failed independently: %#v", promise)
	}
	if _, exists := rt.State.Promises[outer.Id]; exists {
		t.Fatalf("failed outer scope retained inner Promise state: %#v", rt.State.Promises[outer.Id])
	}
	for _, fr := range []*frame{outer, inner, leaf} {
		if fr.Resolved != nil || fr.Backlog != nil || fr.Awaiting != nil || fr.Tasks != nil || fr.taskState.Load() != frameTaskEmpty || fr.Trigger.Payload != nil {
			t.Fatalf("failed frame retained execution state: %#v", fr)
		}
		if _, exists := rt.State.Mails[fr.Id]; exists {
			t.Fatalf("failed frame retained mails: %s", fr.Id)
		}
		if _, exists := rt.State.Outputs[fr.Id]; exists {
			t.Fatalf("failed frame retained outputs: %s", fr.Id)
		}
		if _, exists := rt.State.Promises[fr.Id]; exists {
			t.Fatalf("failed frame retained Promises: %s", fr.Id)
		}
		if _, exists := rt.State.Rack[fr.Id]; exists {
			t.Fatalf("failed frame retained cargo: %s", fr.Id)
		}
	}
	if _, exists := rt.State.Buffers[leaf.Id]; exists {
		t.Fatalf("failed suspended frame retained task buffers: %s", leaf.Id)
	}
	if _, exists := rt.State.Buffers[outer.Id]; exists {
		t.Fatalf("failed async frame retained task buffers: %s", outer.Id)
	}
	if outer.Trigger.As != "outerResult" || outer.Trigger.PromiseId != "outer-promise" ||
		inner.Trigger.As != "innerResult" || inner.Trigger.PromiseId != "inner-promise" || leaf.Trigger.As != "leafResult" {
		t.Fatalf("failed frames lost trigger metadata: outer=%#v inner=%#v leaf=%#v", outer.Trigger, inner.Trigger, leaf.Trigger)
	}
}

func TestFillTasksOrdersBacklogTargetsAndPreservesCommandOrder(t *testing.T) {
	main := &frame{
		Id: MainFrameId, Dock: START, Status: StatusRunning,
		Backlog: map[string][]command{
			"c": {{TaskId: "c", FrameId: MainFrameId, Route: Route{Target: "c"}}},
			"a": {{TaskId: "a", FrameId: MainFrameId, Route: Route{Target: "a"}}},
			"b": {
				{TaskId: "b1", FrameId: MainFrameId, Route: Route{Target: "b"}},
				{TaskId: "b2", FrameId: MainFrameId, Route: Route{Target: "b"}},
			},
		},
	}
	rt := &runtime{
		graph: &Graph{
			nodes: map[string]node{"a": {name: "a"}, "b": {name: "b"}, "c": {name: "c"}},
			islands: map[string]islandInfo{START: {
				dock: START, nodes: map[string]struct{}{"a": {}, "b": {}, "c": {}},
			}},
		},
		vessel: vessel{State: &state{
			Frames: []*frame{main}, FramePos: map[string]int{MainFrameId: 0},
			Outputs:  map[string]map[string]map[string]*objects.Value{},
			Promises: map[string]map[string]PromiseState{}, Mails: map[string][]Mail{},
		}},
	}
	rt.fillTasks()
	if len(main.Tasks) != 3 || main.Tasks[0].Request.Target != "a" || main.Tasks[1].Request.Target != "b" || main.Tasks[2].Request.Target != "c" {
		t.Fatalf("backlog targets were not ordered: %#v", main.Tasks)
	}
	if got := []string{main.Tasks[1].SrcCmds[0].TaskId, main.Tasks[1].SrcCmds[1].TaskId}; !slices.Equal(got, []string{"b1", "b2"}) {
		t.Fatalf("same-target command order changed: %#v", got)
	}
}

func TestFillTasksOrdersChildFramesByDockName(t *testing.T) {
	main := &frame{
		Id: MainFrameId, Dock: START, Status: StatusRunning,
		Backlog: map[string][]command{
			"zDock": {{TaskId: "z", FrameId: MainFrameId, Route: Route{Target: "zDock"}}},
			"aDock": {{TaskId: "a", FrameId: MainFrameId, Route: Route{Target: "aDock"}}},
		},
	}
	rt := &runtime{
		graph: &Graph{
			nodes: map[string]node{
				"aDock": {name: "aDock", dock: true},
				"zDock": {name: "zDock", dock: true},
			},
			islands: map[string]islandInfo{START: {
				dock: START, nodes: map[string]struct{}{"aDock": {}, "zDock": {}},
			}},
		},
		vessel: vessel{State: &state{
			Frames: []*frame{main}, FramePos: map[string]int{MainFrameId: 0},
			Outputs:  map[string]map[string]map[string]*objects.Value{},
			Promises: map[string]map[string]PromiseState{}, Mails: map[string][]Mail{},
		}},
	}
	rt.fillTasks()
	if len(rt.State.Frames) != 3 || rt.State.Frames[1].Dock != "aDock" || rt.State.Frames[2].Dock != "zDock" {
		t.Fatalf("child frame order is unstable: %#v", rt.State.Frames)
	}
	if !slices.Equal(main.Awaiting, []string{"f0/0", "f0/1"}) {
		t.Fatalf("unexpected awaiting order: %#v", main.Awaiting)
	}
}

func TestFillTasksOrdersReverseIgnitionTargets(t *testing.T) {
	main := &frame{
		Id: MainFrameId, Dock: START, Status: StatusRunning,
		Backlog: map[string][]command{
			"target": {{TaskId: "target", FrameId: MainFrameId, Route: Route{Target: "target"}}},
		},
	}
	rt := &runtime{
		graph: &Graph{
			nodes: map[string]node{
				"a":      {name: "a", edgeOut: map[string]int{"target": COMMONEDGE}},
				"b":      {name: "b", edgeOut: map[string]int{"target": COMMONEDGE}},
				"target": {name: "target", edgeIn: map[string]int{"b": COMMONEDGE, "a": COMMONEDGE}},
			},
			islands: map[string]islandInfo{START: {
				dock: START, nodes: map[string]struct{}{"a": {}, "b": {}, "target": {}},
			}},
		},
		vessel: vessel{State: &state{
			Frames: []*frame{main}, FramePos: map[string]int{MainFrameId: 0},
			Outputs:  map[string]map[string]map[string]*objects.Value{},
			Promises: map[string]map[string]PromiseState{}, Mails: map[string][]Mail{},
		}},
	}
	rt.fillTasks()
	if len(main.Tasks) != 2 || main.Tasks[0].Request.Target != "a" || main.Tasks[1].Request.Target != "b" {
		t.Fatalf("reverse ignition order is unstable: %#v", main.Tasks)
	}
}

func TestRequiredDependencyMapKeepsUnresolvedConditionOrigin(t *testing.T) {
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
	next("seed", []string{"required"}...)
	next("required", []string{"target"}...)
	keymap("optional", "target", map[string]string{"value": "optional"})

	builder := (&Builder{}).
		AddFuncActor("seed", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue(true)}, nil
		}, optionsFor("seed", &NodeOptions{Next: []string{"seedRouter"}})).
		AddFuncRouter("seedRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "optional"}}, nil
			}
		})("", nil), optionsFor("seed", &NodeOptions{Next: []string{"optional"}})).
		AddFuncActor("required", nil, optionsFor("required", nil)).
		AddFuncActor("optional", nil, optionsFor("optional", nil)).
		AddFuncActor("target", nil, optionsFor("target", nil)).
		SetEntry("seed", nil).
		SetExit("target", nil)
	graph, err := builder.Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	expected := map[string]map[string]int{
		"target":     {"optional": 10, "required": COMMONEDGE},
		"optional":   {"seedRouter": CONDITIONEDGE},
		"required":   {"seed": COMMONEDGE, "seedRouter": CONDITIONEDGE},
		"seedRouter": {"seed": COMMONEDGE},
		"seed":       {START: COMMONEDGE},
	}
	island := graph.islands[START]
	rt := &runtime{graph: graph}
	if got := rt.requiredDependencyMap(&frame{Id: MainFrameId}, island, "target"); !reflect.DeepEqual(got, expected) {
		t.Fatalf("unexpected required dependencies: got=%#v want=%#v", got, expected)
	}
}

func TestConditionDependencyEvaluatesUnresolvedAuthor(t *testing.T) {
	for _, tt := range []struct {
		name     string
		selected bool
	}{
		{name: "selected", selected: true},
		{name: "rejected"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var gateCalls atomic.Int64
			var optionalCalls atomic.Int64
			var targetCalls atomic.Int64
			var targetOptional string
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
			next("_entry", []string{"launch", "gate"}...)
			keymap("_entry", "gate", nil)
			next("launch", []string{"target"}...)
			keymap("optional", "target", map[string]string{"value": "optional"})

			builder := (&Builder{}).
				AddFuncActor("launch", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return nil, nil
				}, optionsFor("launch", nil)).
				AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					gateCalls.Add(1)
					return map[string]*objects.Value{"gate": objects.NewValue(true)}, nil
				}, optionsFor("gate", &NodeOptions{Next: []string{"gateRouter"}})).
				AddFuncRouter("gateRouter", (func(_ string, _ map[string][]Route) RouterFunc {
					return func(context.Context, map[string]*objects.Value) ([]Route, error) {
						if tt.selected {
							return []Route{{Target: "optional"}}, nil
						}
						return nil, nil
					}
				})("", nil), optionsFor("gate", &NodeOptions{Next: []string{"optional"}})).
				AddFuncActor("optional", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					optionalCalls.Add(1)
					return map[string]*objects.Value{"value": objects.NewValue("selected")}, nil
				}, optionsFor("optional", nil)).
				AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
					targetCalls.Add(1)
					targetOptional = objects.ValueTo[string](input["optional"])
					return nil, nil
				}, optionsFor("target", nil)).
				AddActor("_entry", nil, optionsFor("_entry", nil)).
				SetEntry("_entry", nil).
				SetExit("target", nil)
			graph, err := builder.Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}

			graph.Launch(Config{}).Range(func(Event) {})
			if gateCalls.Load() != 1 || targetCalls.Load() != 1 {
				t.Fatalf("unexpected calls: gate=%d target=%d", gateCalls.Load(), targetCalls.Load())
			}
			if tt.selected {
				if optionalCalls.Load() != 1 || targetOptional != "selected" {
					t.Fatalf("selected branch was not awaited: optional=%d input=%q", optionalCalls.Load(), targetOptional)
				}
			} else if optionalCalls.Load() != 0 || targetOptional != "" {
				t.Fatalf("rejected branch should be abandoned: optional=%d input=%q", optionalCalls.Load(), targetOptional)
			}
		})
	}
}
func TestConditionDependencyKeepsOtherUnresolvedAuthors(t *testing.T) {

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
	next("_entry", []string{"target"}...)
	keymap("_entry", "rejected", nil)
	keymap("_entry", "unresolved", nil)
	keymap("branch", "target", nil)

	graph, err := (&Builder{}).
		AddFuncRouter("rejected", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return nil, nil
			}
		})("", nil), optionsFor("rejected", &NodeOptions{Next: []string{"branch"}})).
		AddFuncRouter("unresolved", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return nil, nil
			}
		})("", nil), optionsFor("unresolved", &NodeOptions{Next: []string{"branch"}})).
		AddFuncActor("branch", nil, optionsFor("branch", nil)).
		AddFuncActor("target", nil, optionsFor("target", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("target", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	main := &frame{
		Id: MainFrameId, Dock: START, Status: StatusRunning, Resolved: []string{START, "rejected"},
		Backlog: map[string][]command{
			"target": {{TaskId: "target", FrameId: MainFrameId, Route: Route{Target: "target"}}},
		},
	}
	rt := &runtime{
		graph: graph,
		vessel: vessel{State: &state{
			Frames: []*frame{main}, FramePos: map[string]int{MainFrameId: 0},
			Outputs:  map[string]map[string]map[string]*objects.Value{},
			Promises: map[string]map[string]PromiseState{}, Mails: map[string][]Mail{},
		}},
	}

	deps := rt.requiredDependencyMap(main, graph.islands[START], "target")
	if deps["branch"]["rejected"] != 0 || deps["branch"]["unresolved"] != CONDITIONEDGE {
		t.Fatalf("condition authors resolved incorrectly: %#v", deps)
	}
}

func TestRuntimeFrameNodePendingIncludesBacklogTasksAndQueue(t *testing.T) {
	newTask := func(frameId, target string) *task {
		return &task{FrameId: frameId, Request: &request{Target: target}}
	}
	rt := &runtime{}
	for _, tt := range []struct {
		name  string
		frame *frame
	}{
		{name: "backlog", frame: &frame{Id: "f", Backlog: map[string][]command{"target": {{}}}}},
		{name: "task", frame: &frame{Id: "f", Tasks: []*task{newTask("f", "target")}}},
		{name: "queue", frame: &frame{Id: "f", Queue: []*task{newTask("f", "target")}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !rt.frameNodePending(tt.frame, "target") {
				t.Fatal("target should be pending")
			}
			if rt.frameNodePending(tt.frame, "other") {
				t.Fatal("unrelated target should not be pending")
			}
		})
	}
	if rt.frameNodePending(nil, "target") {
		t.Fatal("nil frame should not report pending work")
	}
}
