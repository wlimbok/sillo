package graph

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestRouteAsBindsOrdinaryTaskOutputAndAwait(t *testing.T) {
	var checked bool
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "collect", Await: []string{"result"}}, {Target: "worker", As: "result"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "collect"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("done")}, nil
		}, nil).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, exists := GetSpirit(ctx).GetPromises([]string{"result"})
			promise := states[0]
			checked = exists[0] && promise.Status == PromiseCompleted && objects.ValueTo[string](promise.Result["value"]) == "done"
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted || !checked {
		t.Fatalf("unexpected run: status=%q checked=%v", status, checked)
	}
}

func TestRouteAwaitUnregisteredPromiseFailsWhenNoNextNode(t *testing.T) {
	var collected, otherRan bool
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "collect", Await: []string{"zPromise", "aPromise"}}, {Target: "other"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"collect", "other"}}).
		AddFuncActor("collect", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			collected = true
			return nil, nil
		}, nil).
		AddFuncActor("other", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			otherRan = true
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	var eof Event
	var errMsg string
	if err := g.Launch(Config{}).Range(func(event Event) {
		switch event.Name {
		case ErrEvent:
			errMsg = objects.ValueTo[string](event.Data["errMsg"])
		case EofEvent:
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	const want = "not end but no next node to run"
	if collected {
		t.Fatal("node ran with an unregistered Await Promise")
	}
	if !otherRan {
		t.Fatal("ready node did not run while an Await Promise was still unregistered")
	}
	if errMsg != want {
		t.Fatalf("unexpected error event: %q", errMsg)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	if reason := objects.ValueTo[string](eof.Data["reason"]); reason != want {
		t.Fatalf("unexpected reason: %q", reason)
	}
}

func TestRouteAwaitAcceptsPromiseRegisteredLater(t *testing.T) {
	var produced, collected bool
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "later"}, {Target: "collect", Await: []string{"result"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"later", "collect"}}).
		AddFuncRouter("later", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "produce", As: "result"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"produce"}}).
		AddFuncActor("produce", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			produced = true
			return map[string]*objects.Value{"value": objects.NewValue("done")}, nil
		}, nil).
		AddFuncActor("collect", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			collected = true
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	var eof Event
	if err := g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			eof = event
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if !produced || !collected {
		t.Fatalf("late Promise registration did not complete the Await route: produced=%v collected=%v", produced, collected)
	}
	if status := objects.ValueTo[string](eof.Data["status"]); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestDockCommandWaitsForAwaitBeforeCreatingChildFrame(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "gate", As: "gate"},
					{Target: "dock", As: "result", Await: []string{"gate"}},
					{Target: "collect", Await: []string{"result"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"gate", "dock", "collect"}}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"ready": objects.NewValue(true)}, nil
		}, nil).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("done")}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("collect", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	executors := []string{}
	status := ""
	_ = g.Launch(Config{}).Range(func(event Event) {
		if event.Name == TaskStartEvent {
			executors = append(executors, objects.ValueTo[string](event.Meta["_executor"]))
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	gateIndex := slices.Index(executors, "gate")
	dockIndex := slices.Index(executors, "dock")
	if status != RuntimeStatusCompleted || gateIndex < 0 || dockIndex <= gateIndex {
		t.Fatalf("dock child ignored Await: status=%q executors=%#v", status, executors)
	}
}

func TestRouteAwaitSeparatesReadyAndPendingCommandsForSameTarget(t *testing.T) {
	var mu sync.Mutex
	events := []string{}
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "worker", As: "job"},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("start")}},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("complete")}, Await: []string{"job"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "entry"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue(true)}, nil
		}, nil).
		AddFuncActor("entry", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			mu.Lock()
			events = append(events, objects.ValueTo[string](input["event"]))
			done := len(events) == 2
			mu.Unlock()
			return map[string]*objects.Value{"done": objects.NewValue(done)}, nil
		}, &NodeOptions{Next: []string{"entryRouter"}}).
		AddFuncRouter("entryRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				if objects.ValueTo[bool](input["done"]) {
					return []Route{{Target: "_exit"}}, nil
				}
				return nil, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("source", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(events, []string{"start", "complete"}) {
		t.Fatalf("ready command consumed pending command: %#v", events)
	}
}

func TestCompletedPromisesFromSameSourceReenterSequentially(t *testing.T) {
	var mu sync.Mutex
	events := []string{}
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "worker", Payload: map[string]*objects.Value{"value": objects.NewValue("a")}, As: "first"},
					{Target: "worker", Payload: map[string]*objects.Value{"value": objects.NewValue("b")}, As: "second"},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("first")}, Await: []string{"first"}},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("second")}, Await: []string{"second"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "entry"}}).
		AddFuncActor("worker", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": input["value"]}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("entry", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			mu.Lock()
			events = append(events, objects.ValueTo[string](input["event"]))
			done := len(events) == 2
			mu.Unlock()
			return map[string]*objects.Value{"done": objects.NewValue(done)}, nil
		}, &NodeOptions{Next: []string{"entryRouter"}}).
		AddFuncRouter("entryRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				if objects.ValueTo[bool](input["done"]) {
					return []Route{{Target: "_exit"}}, nil
				}
				return nil, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("source", nil).
		AddAsync("source", []string{"worker"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(events)
	if !slices.Equal(events, []string{"first", "second"}) {
		t.Fatalf("Promise reentries were overwritten or lost: %#v", events)
	}
}

func TestPlainCommandRunsBeforeReadyPromiseCommandsFromSameSource(t *testing.T) {
	phase := 0
	events := []string{}
	g, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			phase++
			return map[string]*objects.Value{"phase": objects.NewValue(phase)}, nil
		}, &NodeOptions{Next: []string{"sourceRouter"}}).
		AddFuncRouter("sourceRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				if objects.ValueTo[int](input["phase"]) == 1 {
					return []Route{
						{Target: "worker", As: "first"},
						{Target: "worker", As: "second"},
						{Target: "source", Await: []string{"first", "second"}},
					}, nil
				}
				return []Route{
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("await-first")}, Await: []string{"first"}},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("plain")}},
					{Target: "entry", Payload: map[string]*objects.Value{"event": objects.NewValue("await-second")}, Await: []string{"second"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"source", "worker", "entry"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue(true)}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("entry", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			events = append(events, objects.ValueTo[string](input["event"]))
			return map[string]*objects.Value{"done": objects.NewValue(len(events) == 3)}, nil
		}, &NodeOptions{Next: []string{"entryRouter"}}).
		AddFuncRouter("entryRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				if objects.ValueTo[bool](input["done"]) {
					return []Route{{Target: "_exit"}}, nil
				}
				return nil, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("source", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted || !slices.Equal(events, []string{"plain", "await-first", "await-second"}) {
		t.Fatalf("plain/Await priority was not preserved: status=%q events=%#v", status, events)
	}
}

func TestPromiseAndPlainCommandsFromSameSourceFailTogether(t *testing.T) {
	calls := 0
	phase := 0
	g, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			phase++
			return map[string]*objects.Value{"phase": objects.NewValue(phase)}, nil
		}, &NodeOptions{Next: []string{"sourceRouter"}}).
		AddFuncRouter("sourceRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(_ context.Context, input map[string]*objects.Value) ([]Route, error) {
				if objects.ValueTo[int](input["phase"]) == 1 {
					return []Route{{Target: "worker", As: "result"}, {Target: "source", Await: []string{"result"}}}, nil
				}
				return []Route{
					{Target: "entry", Await: []string{"result"}},
					{Target: "entry"},
					{Target: "entry"},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"source", "worker", "entry"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue(true)}, nil
		}, nil).
		AddFuncActor("entry", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls++
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusFailed || calls != 0 {
		t.Fatalf("mixed Promise/plain commands were not rejected: status=%q calls=%d", status, calls)
	}
}

func TestReadyCommandsFromSameSourceStillFailBeforeExecution(t *testing.T) {
	calls := 0
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "entry"}, {Target: "entry"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"entry"}}).
		AddFuncActor("entry", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			calls++
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusFailed || calls != 0 {
		t.Fatalf("duplicate source commands were not rejected: status=%q calls=%d", status, calls)
	}
}

func TestAsyncDockAsCompletesWithoutAwait(t *testing.T) {
	release := make(chan struct{})
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "dock", As: "result"}, {Target: "keeper"}, {Target: "terminator"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"dock", "keeper", "terminator"}}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("async")}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("keeper", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-release
			return nil, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("terminator", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("terminator", nil).
		AddAsync("source", []string{"dock", "keeper"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	deadline := time.Now().Add(time.Second)
	var promise PromiseState
	for time.Now().Before(deadline) {
		run.rt.rwLock.RLock()
		promise = run.rt.State.Promises[MainFrameId]["result"]
		run.rt.rwLock.RUnlock()
		if promise.Status == PromiseCompleted {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if objects.ValueTo[string](promise.Result["value"]) != "async" || promise.Status != PromiseCompleted {
		close(release)
		t.Fatalf("async result was not stored on Promise: %#v", promise)
	}
	close(release)
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if _, exists := run.rt.State.Promises[MainFrameId]; exists {
		t.Fatalf("completed main frame retained Promise state: %#v", run.rt.State.Promises[MainFrameId])
	}
}

func TestLatestRouteAsBindingWins(t *testing.T) {
	var got string
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "old", As: "result"},
					{Target: "latest", As: "result"},
					{Target: "collect", Await: []string{"result"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"old", "latest", "collect"}}).
		AddFuncActor("old", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("old")}, nil
		}, nil).
		AddFuncActor("latest", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("latest")}, nil
		}, nil).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"result"})
			promise := states[0]
			got = objects.ValueTo[string](promise.Result["value"])
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted || got != "latest" {
		t.Fatalf("stale producer overwrote latest As: status=%q value=%q", status, got)
	}
}

func TestRouteAwaitWaitsForAllAsyncDockResults(t *testing.T) {
	var got []string
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{
					{Target: "dock", Payload: map[string]*objects.Value{"value": objects.NewValue("a")}, As: "first"},
					{Target: "dock", Payload: map[string]*objects.Value{"value": objects.NewValue("b")}, As: "second"},
					{Target: "collect", Await: []string{"first", "second"}},
				}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"dock", "collect"}}).
		AddFuncActor("dock", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			value := objects.ValueTo[string](input["value"])
			return map[string]*objects.Value{"value": objects.NewValue(value)}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"first", "second"})
			for _, promise := range states {
				got = append(got, objects.ValueTo[string](promise.Result["value"]))
			}
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		AddAsync("source", []string{"dock"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted || !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("Await did not wait for all vars: status=%q values=%#v", status, got)
	}
}

func TestNestedAsyncDockResolvesOwningFramePromise(t *testing.T) {
	var got string
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "agent", As: "agentResult"}, {Target: "mainCollect", Await: []string{"agentResult"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"agent", "mainCollect"}}).
		AddFuncRouter("agent", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "toolResult"}, {Target: "agentCollect", Await: []string{"toolResult"}}}, nil
			}
		})("", nil), &NodeOptions{Dock: true, Next: []string{"worker", "agentCollect"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("nested")}, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("agentCollect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"toolResult"})
			promise := states[0]
			return map[string]*objects.Value{"value": promise.Result["value"]}, nil
		}, nil).
		AddFuncActor("mainCollect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"agentResult"})
			promise := states[0]
			got = objects.ValueTo[string](promise.Result["value"])
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		AddAsync("agent", []string{"worker"}).
		SetExit("mainCollect", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted || got != "nested" {
		t.Fatalf("nested async result reached wrong frame: status=%q value=%q", status, got)
	}
}

func TestAsyncFrameFailureSettlesPromiseAndContinues(t *testing.T) {
	var observed PromiseState
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "workerResult"}, {Target: "collect", Await: []string{"workerResult"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "collect"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if err := GetSpirit(ctx).SetFrameName("worker"); err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("worker failed")
		}, &NodeOptions{Dock: true}).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"workerResult"})
			observed = states[0]
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		AddAsync("source", []string{"worker"}).
		Build("async-failure")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusCompleted {
		t.Fatalf("async failure stopped graph: %q", status)
	}
	if observed.Status != PromiseFailed || observed.Result != nil || !strings.Contains(observed.Error, "worker failed") {
		t.Fatalf("failed Promise was not observable after Await: %#v", observed)
	}
	if _, exists := run.rt.State.Promises[MainFrameId]; exists {
		t.Fatalf("completed main frame retained Promise state: %#v", run.rt.State.Promises[MainFrameId])
	}
	frames, err := run.Frames("")
	if err != nil {
		t.Fatalf("frames: %v", err)
	}
	worker := slices.IndexFunc(frames, func(fr FrameInfo) bool { return fr.Name == "worker" })
	if worker < 0 || frames[worker].Status != StatusFailed || !strings.Contains(frames[worker].Error, "worker failed") {
		t.Fatalf("async frame failure was not retained: %#v", frames)
	}
}

func TestPromiseRebindReplacesResultAndRejectsStaleCompletion(t *testing.T) {
	rt := &runtime{
		vessel: vessel{State: &state{
			Frames:   []*frame{{Id: MainFrameId}},
			FramePos: map[string]int{MainFrameId: 0},
			Promises: map[string]map[string]PromiseState{},
		}},
	}
	rt.registerPromise(MainFrameId, "result", "old")
	rt.settlePromise(MainFrameId, "result", "old", map[string]*objects.Value{"value": objects.NewValue("old")})
	if value := objects.ValueTo[string](rt.State.Promises[MainFrameId]["result"].Result["value"]); value != "old" {
		t.Fatalf("initial Promise result missing: %q", value)
	}
	rt.registerPromise(MainFrameId, "result", "next")
	if promise := rt.State.Promises[MainFrameId]["result"]; promise.Status != PromisePending || promise.Result != nil {
		t.Fatalf("rebound Promise retained old result: %#v", promise)
	}
	rt.settlePromise(MainFrameId, "result", "old", map[string]*objects.Value{"value": objects.NewValue("stale")})
	if promise := rt.State.Promises[MainFrameId]["result"]; promise.Status != PromisePending || promise.Result != nil {
		t.Fatalf("stale completion changed rebound Promise: %#v", promise)
	}
	rt.registerPromise(MainFrameId, "result", "success")
	rt.settlePromise(MainFrameId, "result", "success", map[string]*objects.Value{"value": objects.NewValue("new")})
	if value := objects.ValueTo[string](rt.State.Promises[MainFrameId]["result"].Result["value"]); value != "new" {
		t.Fatalf("completed Promise result missing: %q", value)
	}
	rt.registerPromise(MainFrameId, "other", "other")
	rt.settlePromise(MainFrameId, "other", "other", map[string]*objects.Value{"value": objects.NewValue("other")})
	states, exists := rt.getPromises(MainFrameId, []string{"result", "other", "missing"})
	if len(states) != 3 || !exists[0] || !exists[1] || exists[2] {
		t.Fatalf("batch read: states=%#v exists=%#v", states, exists)
	}
	states[0].Result["value"] = objects.NewValue("mutated")
	states[1].Result["value"] = objects.NewValue("mutated")
	if value := objects.ValueTo[string](rt.State.Promises[MainFrameId]["result"].Result["value"]); value != "new" {
		t.Fatalf("GetPromise exposed mutable internal result: %q", value)
	}
	if value := objects.ValueTo[string](rt.State.Promises[MainFrameId]["other"].Result["value"]); value != "other" {
		t.Fatalf("GetPromise exposed mutable internal result: %q", value)
	}
}

func TestFailedTaskKeepsPromisePendingUntilResumeSucceeds(t *testing.T) {
	var attempts atomic.Int64
	var result string
	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker", As: "result"}, {Target: "collect", Await: []string{"result"}}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"worker", "collect"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if attempts.Add(1) == 1 {
				panic("retry result")
			}
			return map[string]*objects.Value{"value": objects.NewValue("done")}, nil
		}, nil).
		AddFuncActor("collect", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			states, _ := GetSpirit(ctx).GetPromises([]string{"result"})
			promise := states[0]
			result = objects.ValueTo[string](promise.Result["value"])
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("collect", nil).
		Build("promise-resume")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	threadId := "promise-resume-thread"
	workerTaskId := ""
	firstStatus := ""
	first := g.Launch(Config{Storer: storer, ThreadId: threadId})
	_ = first.Range(func(event Event) {
		if event.Name == TaskStartEvent && objects.ValueTo[string](event.Meta["_executor"]) == "worker" {
			workerTaskId = objects.ValueTo[string](event.Meta["_task_id"])
		}
		if event.Name == EofEvent {
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	})
	if firstStatus != RuntimeStatusNodeFailed || workerTaskId == "" {
		t.Fatalf("unexpected first run: status=%q task=%q", firstStatus, workerTaskId)
	}
	if promise := first.rt.State.Promises[MainFrameId]["result"]; promise.Status != PromisePending || promise.Result != nil {
		t.Fatalf("failed attempt settled Promise: %#v", promise)
	}
	second := g.Launch(Config{
		Storer: storer, ThreadId: threadId,
		ResumeInput: map[string]map[string]*objects.Value{workerTaskId: {"retry": objects.NewValue(true)}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted || attempts.Load() != 2 || result != "done" {
		t.Fatalf("resume did not complete Promise: status=%q attempts=%d result=%q", status, attempts.Load(), result)
	}
	if _, exists := second.rt.State.Promises[MainFrameId]; exists {
		t.Fatalf("completed resumed frame retained Promise state: %#v", second.rt.State.Promises[MainFrameId])
	}
}
