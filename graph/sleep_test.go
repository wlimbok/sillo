package graph

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestSleepParksSameTaskUntilReadyAt(t *testing.T) {
	const delay = 100 * time.Millisecond
	var attempts atomic.Uint32
	var firstTask atomic.Pointer[task]
	var secondTask atomic.Pointer[task]
	var parkedAt atomic.Int64
	var resumedAt atomic.Int64
	var pingAt atomic.Int64
	var downstream atomic.Bool

	g, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &NodeOptions{Next: []string{"hold", "ping"}}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			attempt := attempts.Add(1)
			sp := GetSpirit(ctx)
			if attempt == 1 {
				firstTask.Store(sp.task)
				if err := sp.SetCache("kept", objects.NewValue(true)); err != nil {
					return nil, err
				}
				parkedAt.Store(time.Now().UnixNano())
				sp.Sleep(delay)
				return nil, nil
			}
			secondTask.Store(sp.task)
			if sp.GetCaches([]string{"kept"})[0] == nil {
				return nil, errors.New("sleep released the task cache")
			}
			sp.Sleep(delay)
			resumedAt.Store(time.Now().UnixNano())
			return nil, nil
		}, &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("ping", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			for parkedAt.Load() == 0 {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(5 * time.Millisecond)
			sp := GetSpirit(ctx)
			if err := sp.PostMail("", MainFrameName, Mail{Type: "wake", Body: map[string]*objects.Value{"ok": objects.NewValue(true)}}); err != nil {
				return nil, err
			}
			pingAt.Store(time.Now().UnixNano())
			return nil, nil
		}, &NodeOptions{Dock: true}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if attempts.Load() != 2 {
				return nil, errors.New("downstream ran before sleep returned")
			}
			downstream.Store(true)
			return nil, nil
		}, nil).
		SetEntry("source", nil).
		SetExit("next", nil).
		AddAsync("source", []string{"ping"}).
		Build("sleep-same-task")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(Config{})
	var taskIDs []string
	var retryCount, taskEndCount int
	var status string
	if err := run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
		if objects.ValueTo[string](event.Meta["_executor"]) != "hold" {
			return
		}
		switch event.Name {
		case TaskStartEvent:
			taskIDs = append(taskIDs, objects.ValueTo[string](event.Meta["_task_id"]))
		case RetryEvent:
			retryCount++
		case TaskEndEvent:
			taskEndCount++
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	first := firstTask.Load()
	second := secondTask.Load()
	if first == nil || second == nil || first != second {
		t.Fatalf("sleep did not reuse the same task: first=%p second=%p", first, second)
	}
	if attempts.Load() != 2 || retryCount != 0 || taskEndCount != 1 || len(taskIDs) != 2 || taskIDs[0] == "" || taskIDs[0] != taskIDs[1] {
		t.Fatalf("unexpected sleep execution: attempts=%d retries=%d taskEnds=%d tasks=%#v", attempts.Load(), retryCount, taskEndCount, taskIDs)
	}
	if !first.ReadyAt.IsZero() {
		t.Fatalf("completed sleep kept ReadyAt: %s", first.ReadyAt)
	}
	waited := time.Duration(resumedAt.Load() - parkedAt.Load())
	if resumedAt.Load() == 0 || waited < delay {
		t.Fatalf("sleep returned before duration: waited=%s delay=%s", waited, delay)
	}
	if pingAt.Load() == 0 || pingAt.Load() < parkedAt.Load() || pingAt.Load() > resumedAt.Load() {
		t.Fatalf("wake was not delivered during the sleep: parked=%d ping=%d resumed=%d", parkedAt.Load(), pingAt.Load(), resumedAt.Load())
	}
	if !downstream.Load() {
		t.Fatal("downstream did not run")
	}
}

func TestSleepZeroDurationDoesNotPark(t *testing.T) {
	var attempts atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			attempts.Add(1)
			GetSpirit(ctx).Sleep(0)
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("hold", nil).
		Build("sleep-zero")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if attempts.Load() != 1 {
		t.Fatalf("zero duration parked the task: attempts=%d", attempts.Load())
	}
}

func TestSleepNonPositiveDurationDoesNotPark(t *testing.T) {
	var attempts atomic.Uint32
	g, err := (&Builder{}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			attempts.Add(1)
			GetSpirit(ctx).Sleep(-time.Millisecond)
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("hold", nil).
		Build("sleep-negative")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if attempts.Load() != 1 {
		t.Fatalf("negative duration parked the task: attempts=%d", attempts.Load())
	}
}

func TestSleepWithoutRuntimeReturns(t *testing.T) {
	(spirit{}).Sleep(time.Second)
}

func TestSleepTwiceThenContinues(t *testing.T) {
	const delay = 40 * time.Millisecond
	var entries atomic.Int32
	var finished atomic.Bool
	g, err := (&Builder{}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			entries.Add(1)
			sp := GetSpirit(ctx)
			sp.Sleep(delay)
			sp.Sleep(delay)
			finished.Store(true)
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("hold", nil).
		Build("sleep-twice")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := time.Now()
	var status string
	if err := g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted || !finished.Load() {
		t.Fatalf("second sleep did not finish: status=%s finished=%v entries=%d", status, finished.Load(), entries.Load())
	}
	if entries.Load() != 3 {
		t.Fatalf("unexpected entries: %d", entries.Load())
	}
	if waited := time.Since(started); waited < 2*delay || waited >= 4*delay {
		t.Fatalf("two sleeps did not both wait: %s", waited)
	}
}

func TestRetrySleepWaitsItsOwnDuration(t *testing.T) {
	var attempts atomic.Int32
	var started atomic.Int64
	g, err := (&Builder{}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if attempts.Add(1) == 1 {
				return nil, errors.New("fail once")
			}
			if started.Load() == 0 {
				started.Store(time.Now().UnixNano())
			}
			GetSpirit(ctx).Sleep(150 * time.Millisecond)
			if time.Since(time.Unix(0, started.Load())) < 100*time.Millisecond {
				return nil, errors.New("sleep skipped the duration")
			}
			return nil, nil
		}, &NodeOptions{Policy: retryNodePolicy(RetryPolicy{MaxAttempts: 1, Backoff: RetryBackoff{InitialDelay: time.Millisecond}})}).
		SetEntry("hold", nil).
		SetExit("hold", nil).
		Build("retry-then-sleep")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	wall := time.Now()
	var status string
	if err := g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted || attempts.Load() != 3 {
		t.Fatalf("retry sleep: status=%s attempts=%d", status, attempts.Load())
	}
	if time.Since(wall) < 150*time.Millisecond {
		t.Fatalf("retry did not wait for its own sleep: %s", time.Since(wall))
	}
}

func TestRouterSleepDoesNotRerunActor(t *testing.T) {
	const delay = 40 * time.Millisecond
	var actorEntries atomic.Int32
	var routerEntries atomic.Int32
	g, err := (&Builder{}).
		AddFuncRouter("hold", func(ctx context.Context, _ map[string]*objects.Value) ([]Route, error) {
			routerEntries.Add(1)
			GetSpirit(ctx).Sleep(delay)
			GetSpirit(ctx).Sleep(delay)
			return []Route{{Target: "next"}}, nil
		}, &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("next", nil).
		Build("router-sleep")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	n := g.nodes["hold"]
	n.actor = ActorFunc(func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
		actorEntries.Add(1)
		GetSpirit(ctx).Sleep(0)
		return nil, nil
	})
	n.exec = (&Builder{}).buildExecutor(n.actor, n.router)
	g.nodes["hold"] = n

	started := time.Now()
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q actor=%d router=%d", status, actorEntries.Load(), routerEntries.Load())
	}
	if actorEntries.Load() != 1 || routerEntries.Load() != 3 {
		t.Fatalf("router sleep reran the actor or reused the actor count: actor=%d router=%d", actorEntries.Load(), routerEntries.Load())
	}
	if waited := time.Since(started); waited < 2*delay || waited >= 4*delay {
		t.Fatalf("router sleeps did not wait on their own: %s", waited)
	}
}

func TestReturnedSleepDoesNotWaitAgainAfterSuspend(t *testing.T) {
	const delay = 80 * time.Millisecond
	var entries atomic.Int32
	g, err := (&Builder{}).
		AddFuncActor("hold", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			entries.Add(1)
			sp := GetSpirit(ctx)
			sp.Sleep(delay)
			if sp.ResumeValue() == nil {
				sp.Suspend(map[string]*objects.Value{"waiting": objects.NewValue(true)})
			}
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("hold", nil).
		Build("sleep-then-suspend")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "sleep-suspend"})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("unexpected first status: %q", status)
	}
	var taskId string
	for _, task := range first.rt.Tasks() {
		if task.Request != nil && task.Request.Target == "hold" {
			taskId = task.Id
		}
	}
	if taskId == "" {
		t.Fatal("suspended task was not kept")
	}
	resumed := time.Now()
	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "sleep-suspend",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput:  map[string]map[string]*objects.Value{taskId: {"resume": objects.NewValue(true)}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected resume status: %q entries=%d", status, entries.Load())
	}
	if entries.Load() != 3 {
		t.Fatalf("unexpected entries: %d", entries.Load())
	}
	if waited := time.Since(resumed); waited >= delay {
		t.Fatalf("returned sleep waited again after suspend: %s", waited)
	}
}
