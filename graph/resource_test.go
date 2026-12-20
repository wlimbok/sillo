package graph

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wlimbok/sillo/internal/objects"
)

type testResource func(context.Context, map[string]*objects.Value) (any, string, error)

func (resource testResource) Load(ctx context.Context, input map[string]*objects.Value) (any, string, error) {
	return resource(ctx, input)
}

func TestBuilderAddResourceLoadsAndReturnsKey(t *testing.T) {
	loads := 0
	compiled, err := (&Builder{}).
		AddResource("client", testResource(func(context.Context, map[string]*objects.Value) (any, string, error) {
			loads++
			return "resource", "resourceKey", nil
		}), nil).
		SetEntry("client", nil).
		SetExit("client", nil).
		Build()
	if err != nil {
		t.Fatalf("build resource graph: %v", err)
	}
	if _, ok := compiled.nodes["client"].actor.(Resource); !ok {
		t.Fatal("resource was not retained as node actor")
	}
	run := compiled.Launch(Config{})
	var key string
	_ = run.Range(func(event Event) {
		if event.Name == EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			key = objects.ValueTo[string](output["resourceKey"])
		}
	})
	if loads != 1 || key != "client" {
		t.Fatalf("unexpected resource execution: loads=%d key=%q", loads, key)
	}
	if value := run.rt.slot.Load(run.rt.resourceSlotKey(MainFrameId, "client")); value != nil {
		t.Fatalf("completed frame retained resource: %#v", value)
	}
}

func TestSpiritGetResourceReloadsMissingSlotValue(t *testing.T) {
	loads := 0
	inputs := []string{}
	compiled, err := (&Builder{}).
		AddResource("client", testResource(func(_ context.Context, input map[string]*objects.Value) (any, string, error) {
			loads++
			inputs = append(inputs, objects.ValueTo[string](input["config"]))
			return loads, "resourceKey", nil
		}), &NodeOptions{Next: []string{"use"}}).
		AddFuncActor("use", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			sp.rt.slot.Delete(sp.rt.resourceSlotKey(sp.task.FrameId, "client"))
			value, err := sp.GetResource(ctx, "client")
			if err != nil {
				return nil, err
			}
			return map[string]*objects.Value{"value": objects.NewValue(value)}, nil
		}, nil).
		SetEntry("client", nil).
		SetExit("use", nil).
		Build()
	if err != nil {
		t.Fatalf("build resource reload graph: %v", err)
	}
	var value int
	_ = compiled.Launch(Config{Input: map[string]*objects.Value{
		"config": objects.NewValue("saved"),
	}}).Range(func(event Event) {
		if event.Name == EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			value = objects.ValueTo[int](output["value"])
		}
	})
	if loads != 2 || value != 2 || len(inputs) != 2 || inputs[0] != "saved" || inputs[1] != "saved" {
		t.Fatalf("resource was not reloaded from saved input: loads=%d value=%d inputs=%#v", loads, value, inputs)
	}
}

func TestBuilderAddFuncResource(t *testing.T) {
	compiled, err := (&Builder{}).
		AddFuncResource("client", func(_ context.Context, input map[string]*objects.Value) (any, string, error) {
			return objects.ValueTo[string](input["config"]), "clientKey", nil
		}, nil).
		SetEntry("client", nil).
		SetExit("client", nil).
		Build()
	if err != nil {
		t.Fatalf("build func resource: %v", err)
	}
	var key string
	_ = compiled.Launch(Config{Input: map[string]*objects.Value{
		"config": objects.NewValue("configured"),
	}}).Range(func(event Event) {
		if event.Name == EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			key = objects.ValueTo[string](output["clientKey"])
		}
	})
	if key != "client" {
		t.Fatalf("unexpected func resource key: %q", key)
	}
}

func TestComponentAddsResource(t *testing.T) {
	loads := 0
	component := (&Component{}).
		AddActor("root", nil, &NodeOptions{Dock: true, Next: []string{"client"}}).
		AddFuncResource("client", func(context.Context, map[string]*objects.Value) (any, string, error) {
			loads++
			return "resource", "clientKey", nil
		}, nil).
		SetRoot("root")
	compiled, err := (&Builder{}).
		AddComponent("component", func() (*Component, error) { return component, nil }).
		AddActor("entry", nil, &NodeOptions{Next: []string{"component"}}).
		SetEntry("entry", nil).
		SetExit("entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build component resource: %v", err)
	}
	_ = compiled.Launch(Config{}).Range(func(Event) {})
	if loads != 1 {
		t.Fatalf("component resource loads: %d", loads)
	}
}

func TestSpiritGetResourceLoadsOncePerFrame(t *testing.T) {
	var loads atomic.Int32
	loadStarted := make(chan struct{})
	releaseLoad := make(chan struct{})
	compiled, err := (&Builder{}).
		AddFuncResource("client", func(context.Context, map[string]*objects.Value) (any, string, error) {
			count := loads.Add(1)
			if count == 2 {
				close(loadStarted)
				<-releaseLoad
			}
			return int(count), "clientKey", nil
		}, &NodeOptions{Next: []string{"use"}}).
		AddFuncActor("use", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			sp.rt.slot.Delete(sp.rt.resourceSlotKey(sp.task.FrameId, "client"))
			const readers = 8
			values := make([]int, readers)
			errs := make([]error, readers)
			var wait sync.WaitGroup
			wait.Add(readers)
			for index := range readers {
				go func() {
					defer wait.Done()
					value, err := sp.GetResource(ctx, "client")
					errs[index] = err
					if err == nil {
						values[index] = value.(int)
					}
				}()
			}
			<-loadStarted
			close(releaseLoad)
			wait.Wait()
			for index := range readers {
				if errs[index] != nil || values[index] != 2 {
					return nil, fmt.Errorf("reader %d: value=%d err=%v", index, values[index], errs[index])
				}
			}
			return nil, nil
		}, nil).
		SetEntry("client", nil).
		SetExit("use", nil).
		Build()
	if err != nil {
		t.Fatalf("build concurrent resource graph: %v", err)
	}
	if status := runStatus(compiled.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("concurrent resource run status: %q", status)
	}
	if loads.Load() != 2 {
		t.Fatalf("resource loaded %d times", loads.Load())
	}
}

func TestResourceInputSurvivesCheckpointResume(t *testing.T) {
	loads := 0
	inputs := []string{}
	compiled, err := (&Builder{}).
		AddFuncResource("client", func(_ context.Context, input map[string]*objects.Value) (any, string, error) {
			loads++
			inputs = append(inputs, objects.ValueTo[string](input["config"]))
			return loads, "clientKey", nil
		}, &NodeOptions{Next: []string{"wait"}}).
		AddFuncActor("wait", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if sp.ResumeValue() == nil {
				sp.Suspend(nil)
			}
			value, err := sp.GetResource(ctx, "client")
			if err != nil {
				return nil, err
			}
			return map[string]*objects.Value{"value": objects.NewValue(value)}, nil
		}, nil).
		SetEntry("client", nil).
		SetExit("wait", nil).
		Build("resource-checkpoint")
	if err != nil {
		t.Fatalf("build resource checkpoint graph: %v", err)
	}
	store := newMemoryTestStorer()
	first := compiled.Launch(Config{
		Storer: store, ThreadId: "resource-thread",
		Input: map[string]*objects.Value{"config": objects.NewValue("saved")},
	})
	if status := runStatus(first); status != RuntimeStatusSuspended {
		t.Fatalf("first resource run status: %q", status)
	}
	var taskId string
	for _, task := range first.rt.Tasks() {
		if task.Request != nil && task.Request.Target == "wait" {
			taskId = task.Id
		}
	}
	if taskId == "" || first.rt.CheckpointId == "" {
		t.Fatalf("missing resume identity: task=%q checkpoint=%q", taskId, first.rt.CheckpointId)
	}
	second := compiled.Launch(Config{
		Storer: store, ThreadId: "resource-thread", CheckpointId: first.rt.CheckpointId,
		ResumeInput: map[string]map[string]*objects.Value{taskId: {"resume": objects.NewValue(true)}},
	})
	var value int
	_ = second.Range(func(event Event) {
		if event.Name == EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			value = objects.ValueTo[int](output["value"])
		}
	})
	if second.rt.Status != StatusCompleted || loads != 2 || value != 2 || len(inputs) != 2 || inputs[0] != "saved" || inputs[1] != "saved" {
		t.Fatalf("resource resume mismatch: status=%d loads=%d value=%d inputs=%#v", second.rt.Status, loads, value, inputs)
	}
}

func TestBuilderAddResourceRejectsNil(t *testing.T) {
	if _, err := (&Builder{}).
		AddResource("resource", nil, nil).
		Build(); err == nil {
		t.Fatal("nil resource accepted")
	}
	if _, err := (&Builder{}).
		AddFuncResource("resource", nil, nil).
		Build(); err == nil {
		t.Fatal("nil resource func accepted")
	}
}

func TestBuilderAddResourceAllowsDock(t *testing.T) {
	_, err := (&Builder{}).
		AddResource("resource", testResource(func(context.Context, map[string]*objects.Value) (any, string, error) {
			return "value", "resourceKey", nil
		}), &NodeOptions{Dock: true}).
		AddActor("entry", nil, &NodeOptions{Next: []string{"resource"}}).
		SetEntry("entry", nil).
		SetExit("entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build dock resource: %v", err)
	}
}

func TestResourceLoadSleepParks(t *testing.T) {
	loads := 0
	g, err := (&Builder{}).
		AddResource("client", testResource(func(ctx context.Context, _ map[string]*objects.Value) (any, string, error) {
			loads++
			GetSpirit(ctx).Sleep(80 * time.Millisecond)
			return "resource", "resourceKey", nil
		}), nil).
		SetEntry("client", nil).
		SetExit("client", nil).
		Build("resource-sleep")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := time.Now()
	var status, reason string
	if err := g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
			reason = objects.ValueTo[string](event.Data["reason"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted {
		t.Fatalf("resource sleep failed: status=%s reason=%s loads=%d", status, reason, loads)
	}
	if loads != 2 {
		t.Fatalf("resource load entries: %d", loads)
	}
	if time.Since(started) < 80*time.Millisecond {
		t.Fatalf("resource sleep did not park: %s", time.Since(started))
	}
}
