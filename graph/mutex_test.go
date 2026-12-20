package graph

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestMutexSerializesCriticalSections(t *testing.T) {
	var active atomic.Int32
	var overlap atomic.Bool
	var runs atomic.Int32
	critical := ActorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
		if active.Add(1) != 1 {
			overlap.Store(true)
		}
		time.Sleep(5 * time.Millisecond)
		active.Add(-1)
		runs.Add(1)
		return nil, nil
	})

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
	next("_entry", []string{"lockA", "lockB"}...)
	next("lockA", []string{"workA"}...)
	next("workA", []string{"unlockA"}...)
	next("unlockA", []string{"doneA"}...)
	next("lockB", []string{"workB"}...)
	next("workB", []string{"unlockB"}...)
	next("unlockB", []string{"doneB"}...)
	next("doneA", []string{"join"}...)
	next("doneB", []string{"join"}...)

	g, err := (&Builder{}).
		AddActor("lockA", AcquireMutex{Key: "shared"}, optionsFor("lockA", nil)).
		AddFuncActor("workA", critical, optionsFor("workA", nil)).
		AddActor("unlockA", ReleaseMutex{Key: "shared"}, optionsFor("unlockA", nil)).
		AddFuncActor("doneA", nil, optionsFor("doneA", nil)).
		AddActor("lockB", AcquireMutex{Key: "shared"}, optionsFor("lockB", nil)).
		AddFuncActor("workB", critical, optionsFor("workB", nil)).
		AddActor("unlockB", ReleaseMutex{Key: "shared"}, optionsFor("unlockB", nil)).
		AddFuncActor("doneB", nil, optionsFor("doneB", nil)).
		AddFuncActor("join", nil, optionsFor("join", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("join", nil).
		Build("mutex-serial")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	status := runStatus(g.Launch(Config{}))
	if status != RuntimeStatusCompleted || runs.Load() != 2 || overlap.Load() {
		t.Fatalf("unexpected mutex run: status=%q runs=%d overlap=%v", status, runs.Load(), overlap.Load())
	}
}

func TestMutexWaitSurvivesCheckpointResume(t *testing.T) {
	var holdASuspends atomic.Int32
	var holdBRuns atomic.Int32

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
	next("lockA", []string{"holdA", "lockB"}...)
	next("holdA", []string{"unlockA"}...)
	next("unlockA", []string{"doneA"}...)
	next("lockB", []string{"holdB"}...)
	next("holdB", []string{"unlockB"}...)
	next("unlockB", []string{"doneB"}...)
	next("doneA", []string{"join"}...)
	next("doneB", []string{"join"}...)

	g, err := (&Builder{}).
		AddActor("lockA", AcquireMutex{Key: "shared"}, optionsFor("lockA", nil)).
		AddFuncActor("holdA", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if holdASuspends.Add(1) == 1 {
				GetSpirit(ctx).Suspend(map[string]*objects.Value{"waiting": objects.NewValue(true)})
			}
			return nil, nil
		}, optionsFor("holdA", nil)).
		AddActor("unlockA", ReleaseMutex{Key: "shared"}, optionsFor("unlockA", nil)).
		AddFuncActor("doneA", nil, optionsFor("doneA", nil)).
		AddActor("lockB", AcquireMutex{Key: "shared"}, optionsFor("lockB", nil)).
		AddFuncActor("holdB", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			holdBRuns.Add(1)
			return nil, nil
		}, optionsFor("holdB", nil)).
		AddActor("unlockB", ReleaseMutex{Key: "shared"}, optionsFor("unlockB", nil)).
		AddFuncActor("doneB", nil, optionsFor("doneB", nil)).
		AddFuncActor("join", nil, optionsFor("join", nil)).
		SetEntry("lockA", nil).
		SetExit("join", nil).
		Build("mutex-checkpoint")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	storer := newMemoryTestStorer()
	first := g.Launch(Config{Storer: storer, ThreadId: "thread"})
	if status := runStatus(first); status != RuntimeStatusSuspended || first.rt.CheckpointId == "" {
		t.Fatalf("unexpected first status: status=%q checkpoint=%q", status, first.rt.CheckpointId)
	}
	var suspendedTaskId string
	var foundBacklog bool
	for _, task := range first.rt.Tasks() {
		if task.Request.Target == "holdA" {
			suspendedTaskId = task.Id
		}
	}
	for _, fr := range first.rt.frames() {
		for _, cmd := range fr.Backlog["lockB"] {
			if cmd.Target == "lockB" {
				foundBacklog = true
			}
		}
	}
	if suspendedTaskId == "" || !foundBacklog || len(first.rt.State.Mutexes) != 1 {
		t.Fatalf("unexpected suspended mutex state: task=%q backlog=%v mutexes=%#v", suspendedTaskId, foundBacklog, first.rt.State.Mutexes)
	}

	second := g.Launch(Config{
		Storer:       storer,
		ThreadId:     "thread",
		CheckpointId: first.rt.CheckpointId,
		ResumeInput:  map[string]map[string]*objects.Value{suspendedTaskId: {"resume": objects.NewValue(true)}},
	})
	if status := runStatus(second); status != RuntimeStatusCompleted || holdBRuns.Load() != 1 {
		t.Fatalf("unexpected resumed status: status=%q holdB=%d", status, holdBRuns.Load())
	}
}

func TestReleaseUnlockedMutexCompletes(t *testing.T) {
	g, err := (&Builder{}).
		AddActor("unlock", ReleaseMutex{Key: "missing"}, nil).
		SetEntry("unlock", nil).
		SetExit("unlock", nil).
		Build("mutex-unlocked")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	status := runStatus(g.Launch(Config{}))
	if status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
}

func TestMutexPassesInput(t *testing.T) {
	input := map[string]*objects.Value{"name": objects.NewValue("task-1")}
	cases := []struct {
		name string
		node Actor
	}{
		{name: "acquire", node: AcquireMutex{Key: "asyncTasks"}},
		{name: "release", node: ReleaseMutex{Key: "asyncTasks"}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			output, err := tt.node.Perform(context.Background(), input)
			if err != nil {
				t.Fatalf("perform: %v", err)
			}
			if objects.ValueTo[string](output["name"]) != "task-1" {
				t.Fatalf("output = %#v", output)
			}
			output["name"] = objects.NewValue("changed")
			if objects.ValueTo[string](input["name"]) != "task-1" {
				t.Fatalf("input mutated: %#v", input)
			}
		})
	}
}

func TestBuilderRejectsMutexWithoutKey(t *testing.T) {
	cases := []struct {
		name string
		node Actor
	}{
		{name: "acquire", node: AcquireMutex{}},
		{name: "release", node: ReleaseMutex{}},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			_, err := (&Builder{}).
				AddActor("mutex", tt.node, nil).
				SetEntry("mutex", nil).
				SetExit("mutex", nil).
				Build("mutex-missing-key")
			if err == nil {
				t.Fatalf("expected mutex key error")
			}
		})
	}
}

func TestReverseFiredMutexTakesAndReleasesLock(t *testing.T) {
	var held bool
	acquireGraph, err := (&Builder{}).
		AddActor("gate", AcquireMutex{Key: "k"}, &NodeOptions{Next: []string{"job"}}).
		AddFuncActor("job", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			lock := GetSpirit(ctx).rt.State.Mutexes["run:k"]
			held = lock.Locked
			return nil, nil
		}, nil).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"job"}}).
		SetEntry("_entry", nil).
		SetExit("job", nil).
		Build("mutex-reverse-acquire")
	if err != nil {
		t.Fatalf("build acquire graph: %v", err)
	}
	if status := runStatus(acquireGraph.Launch(Config{})); status != RuntimeStatusCompleted || !held {
		t.Fatalf("reverse acquire: status=%q held=%v", status, held)
	}

	var released bool
	releaseGraph, err := (&Builder{}).
		AddActor("hold", AcquireMutex{Key: "k"}, &NodeOptions{Next: []string{"job"}}).
		AddActor("unlock", ReleaseMutex{Key: "k"}, &NodeOptions{Next: []string{"job"}}).
		AddFuncActor("job", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			released = !GetSpirit(ctx).rt.State.Mutexes["run:k"].Locked
			return nil, nil
		}, nil).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"hold"}}).
		SetEntry("_entry", nil).
		SetExit("job", nil).
		Build("mutex-reverse-release")
	if err != nil {
		t.Fatalf("build release graph: %v", err)
	}
	if status := runStatus(releaseGraph.Launch(Config{})); status != RuntimeStatusCompleted || !released {
		t.Fatalf("reverse release: status=%q released=%v", status, released)
	}
}

func TestReleaseFrameUnlocksOwnedMutex(t *testing.T) {
	rt := &runtime{vessel: vessel{State: &state{Mutexes: map[string]mutexState{
		"run:k":     {Locked: true, Frame: "dock"},
		"run:other": {Locked: true, Frame: "main"},
	}}}}
	rt.releaseFrame(&frame{Id: "dock"})
	if _, exists := rt.State.Mutexes["run:k"]; exists {
		t.Fatalf("dock lock remained: %#v", rt.State.Mutexes)
	}
	if !rt.State.Mutexes["run:other"].Locked {
		t.Fatal("released a lock held by another frame")
	}
}
