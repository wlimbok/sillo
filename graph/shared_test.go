package graph

import (
	"context"
	"sync"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestNodeOutputDoesNotWriteShared(t *testing.T) {
	var sharedValue string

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
	next("produce", "consume")

	g, err := (&Builder{}).
		AddFuncActor("produce", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("output")}, nil
		}, optionsFor("produce", nil)).
		AddFuncActor("consume", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sharedValue = objects.ValueTo[string](GetSpirit(ctx).GetShared([]string{"value"})[0])
			return map[string]*objects.Value{"done": objects.NewValue(true)}, nil
		}, optionsFor("consume", nil)).
		SetEntry("produce", nil).
		SetExit("consume", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	g.Launch(Config{}).Range(func(Event) {})
	if sharedValue != "" {
		t.Fatalf("node output should not write shared: %q", sharedValue)
	}
}

func TestLocalSettersRecheckTaskLifecycle(t *testing.T) {
	for _, test := range []struct {
		name     string
		canceled bool
	}{
		{name: "inactive"},
		{name: "canceled", canceled: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			if test.canceled {
				cancel()
			} else {
				defer cancel()
			}
			task := &task{Id: "task", FrameId: MainFrameId}
			rt := &runtime{
				ctx:    ctx,
				rwLock: &sync.RWMutex{},
				vessel: vessel{Status: StatusRunning, State: &state{
					Rack:    make(map[string]map[string]*objects.Value),
					Buffers: make(map[string]map[string]map[string]*objects.Value),
				}},
			}

			if err := rt.setCargo(task, "late", objects.NewValue(true)); err != errTaskInactive {
				t.Fatalf("unexpected cargo error: %v", err)
			}
			if err := rt.setCache(task, "late", objects.NewValue(true)); err != errTaskInactive {
				t.Fatalf("unexpected cache error: %v", err)
			}
			if len(rt.State.Rack) != 0 || len(rt.State.Buffers) != 0 {
				t.Fatalf("local setters accepted late write: rack=%#v buffers=%#v", rt.State.Rack, rt.State.Buffers)
			}
		})
	}
}

func TestSharedWritesRejectTerminalStatuses(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
	}{
		{name: "pending", status: StatusPending},
		{name: "completed", status: StatusCompleted},
		{name: "suspended", status: StatusSuspended},
		{name: "failed", status: StatusFailed},
		{name: "idle", status: StatusIdle},
		{name: "canceled", status: StatusCanceled},
	} {
		t.Run(test.name, func(t *testing.T) {
			rt := &runtime{
				rwLock:    &sync.RWMutex{},
				eventPipe: objects.NewPipe[Event](),
				vessel: vessel{Status: test.status, Shared: map[string]*objects.Value{"kept": objects.NewValue(true)}, State: &state{
					Meta: map[string]*objects.Value{},
				}},
			}
			task := &task{}
			if err := rt.setShared(task, "late_set", objects.NewValue(true)); err == nil {
				t.Fatalf("status %d accepted SetShared", test.status)
			}
			if _, exists := rt.Shared["late_set"]; exists {
				t.Fatalf("status %d changed shared through SetShared", test.status)
			}
			if err := rt.deleteShared(task, []string{"kept"}); err == nil {
				t.Fatalf("status %d accepted deleteShared", test.status)
			}
			if _, exists := rt.Shared["kept"]; !exists {
				t.Fatalf("status %d removed shared through deleteShared", test.status)
			}
		})
	}
}

func TestDeleteSharedRemovesNullAndKeepsOtherKeys(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rt := &runtime{
		ctx:       ctx,
		rwLock:    &sync.RWMutex{},
		eventPipe: objects.NewPipe[Event](),
		vessel: vessel{Status: StatusRunning, Shared: map[string]*objects.Value{
			"task":  objects.NewValue(nil),
			"other": objects.NewValue("gone"),
			"kept":  objects.NewValue("stay"),
		}, State: &state{
			Meta:     map[string]*objects.Value{},
			Frames:   []*frame{{Id: MainFrameId, ctx: ctx}},
			FramePos: map[string]int{MainFrameId: 0},
		}},
	}
	task := &task{FrameId: MainFrameId}
	if err := rt.deleteShared(task, []string{"missing", "task", "other"}); err != nil {
		t.Fatalf("delete keys: %v", err)
	}
	if _, exists := rt.Shared["task"]; exists {
		t.Fatal("null shared key was not removed")
	}
	if _, exists := rt.Shared["other"]; exists {
		t.Fatal("second shared key was not removed")
	}
	if objects.ValueTo[string](rt.Shared["kept"]) != "stay" {
		t.Fatalf("other key changed: %#v", rt.Shared["kept"])
	}
}

func TestBatchStateReadsReturnKeysInOrder(t *testing.T) {
	var caches, cargos, shareds []*objects.Value
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if err := sp.SetCache("a", objects.NewValue("cache-a")); err != nil {
				return nil, err
			}
			if err := sp.SetCache("b", objects.NewValue("cache-b")); err != nil {
				return nil, err
			}
			if err := sp.SetCargo("a", objects.NewValue("cargo-a")); err != nil {
				return nil, err
			}
			if err := sp.SetCargo("b", objects.NewValue("cargo-b")); err != nil {
				return nil, err
			}
			if err := sp.SetShared("a", objects.NewValue("shared-a")); err != nil {
				return nil, err
			}
			if err := sp.SetShared("b", objects.NewValue("shared-b")); err != nil {
				return nil, err
			}
			caches = sp.GetCaches([]string{"b", "missing", "a"})
			cargos = sp.GetCargos([]string{"b", "missing", "a"})
			shareds = sp.GetShared([]string{"b", "missing", "a"})
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var status string
	if err := g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != RuntimeStatusCompleted {
		t.Fatalf("status: %q", status)
	}
	if objects.ValueTo[string](caches[0]) != "cache-b" || caches[1] != nil || objects.ValueTo[string](caches[2]) != "cache-a" {
		t.Fatalf("cache order: %#v", caches)
	}
	if objects.ValueTo[string](cargos[0]) != "cargo-b" || cargos[1] != nil || objects.ValueTo[string](cargos[2]) != "cargo-a" {
		t.Fatalf("cargo order: %#v", cargos)
	}
	if objects.ValueTo[string](shareds[0]) != "shared-b" || shareds[1] != nil || objects.ValueTo[string](shareds[2]) != "shared-a" {
		t.Fatalf("shared order: %#v", shareds)
	}
}

func TestShareAndCargoEventsUseTaskMeta(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("work", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := GetSpirit(ctx)
			if err := sp.SetShared("k", objects.NewValue("v")); err != nil {
				return nil, err
			}
			if err := sp.SetCargo("k", objects.NewValue("v")); err != nil {
				return nil, err
			}
			_ = sp.GetShared([]string{"k"})
			_ = sp.GetCargos([]string{"k"})
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("work", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	ranged := map[string]int{}
	if err := run.Range(func(event Event) {
		if event.Name == ShareEvent || event.Name == RackEvent {
			ranged[event.Name]++
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	found := map[string]*Event{}
	for _, event := range run.History() {
		if event.Name != ShareEvent && event.Name != RackEvent {
			continue
		}
		if found[event.Name] != nil {
			t.Fatalf("read emitted another %s: %#v", event.Name, run.History())
		}
		found[event.Name] = &event
	}
	for _, name := range []string{ShareEvent, RackEvent} {
		event := found[name]
		if ranged[name] != 1 || event == nil {
			t.Fatalf("%s event: ranged=%d found=%v", name, ranged[name], event != nil)
		}
		if _, hasFrame := event.Data["frame"]; hasFrame {
			t.Fatalf("%s data still carries frame: %#v", name, event.Data)
		}
		updates := objects.ValueTo[[]objects.KVS[string, *objects.Value]](event.Data["updates"])
		values := objects.ValueTo[map[string]*objects.Value](event.Data["values"])
		frame := objects.ValueTo[map[string]any](event.Meta["_frame"])
		if frame["id"] != MainFrameId || objects.ValueTo[string](event.Meta["_task_id"]) == "" || objects.ValueTo[string](event.Meta["_executor"]) != "work" || len(updates) != 1 || updates[0].Key != "k" || objects.ValueTo[string](updates[0].Val) != "v" || objects.ValueTo[string](values["k"]) != "v" {
			t.Fatalf("%s event: data=%#v meta=%#v", name, event.Data, event.Meta)
		}
	}
}

func TestBatchStateReadWithoutTask(t *testing.T) {
	var sp spirit
	for _, got := range [][]*objects.Value{
		sp.GetCaches([]string{"a", "b"}),
		sp.GetCargos([]string{"a", "b"}),
		sp.GetShared([]string{"a", "b"}),
	} {
		if len(got) != 2 || got[0] != nil || got[1] != nil {
			t.Fatalf("missing task: %#v", got)
		}
	}
}
