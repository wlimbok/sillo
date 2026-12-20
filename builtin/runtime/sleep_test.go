package runtime

import (
	"context"
	"testing"
	"time"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestSleepNodeRejectsDuration(t *testing.T) {
	requireNodeError(t, Sleep{}, map[string]*objects.Value{"duration": objects.NewValue("1")}, "requires workflow runtime context")
	requireNodeError(t, Sleep{Duration: 1}, nil, "requires workflow runtime context")
}

func TestSleepNodeParksUntilDuration(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("hold", Sleep{Duration: 1.2}, &graph.NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("next", nil).
		Build("runtime-sleep")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := time.Now()
	_, status, events := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if waited := time.Since(started); waited < time.Second || waited >= 2*time.Second {
		t.Fatalf("sleep node did not truncate to one second: %s", waited)
	}
	var starts, ends int
	for _, event := range events {
		if objects.ValueTo[string](event.Meta["_executor"]) != "hold" {
			continue
		}
		switch event.Name {
		case graph.TaskStartEvent:
			starts++
		case graph.TaskEndEvent:
			ends++
		}
	}
	if starts != 2 || ends != 1 {
		t.Fatalf("unexpected sleep node execution: starts=%d ends=%d", starts, ends)
	}
}

func TestSleepNodeNonPositiveDurationDoesNotPark(t *testing.T) {
	for _, duration := range []float64{-2, 0.4} {
		g, err := (&graph.Builder{}).
			AddActor("hold", Sleep{Duration: duration}, nil).
			SetEntry("hold", nil).
			SetExit("hold", nil).
			Build("runtime-sleep-non-positive")
		if err != nil {
			t.Fatalf("build graph: %v", err)
		}
		started := time.Now()
		_, status, events := runRuntimeGraph(t, g, graph.Config{})
		if status != graph.RuntimeStatusCompleted {
			t.Fatalf("unexpected status for %v: %q", duration, status)
		}
		if time.Since(started) >= 50*time.Millisecond {
			t.Fatalf("duration %v parked: %s", duration, time.Since(started))
		}
		var starts int
		for _, event := range events {
			if objects.ValueTo[string](event.Meta["_executor"]) == "hold" && event.Name == graph.TaskStartEvent {
				starts++
			}
		}
		if starts != 1 {
			t.Fatalf("duration %v reentered the node: starts=%d", duration, starts)
		}
	}
}

func TestSleepNodeInputOverridesConfig(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"duration": objects.NewValue(0)}, nil
		}, &graph.NodeOptions{Next: []string{"hold"}, Keymaps: map[string]map[string]string{
			"hold": {"duration": "duration"},
		}}).
		AddActor("hold", Sleep{Duration: 1}, nil).
		SetEntry("source", nil).
		SetExit("hold", nil).
		Build("runtime-sleep-override")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := time.Now()
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if time.Since(started) >= 500*time.Millisecond {
		t.Fatalf("input did not override config duration: %s", time.Since(started))
	}
}

func TestSleepUntilRejectsAt(t *testing.T) {
	requireNodeError(t, SleepUntil{}, map[string]*objects.Value{"at": objects.NewValue(1)}, "must be of type string")
	requireNodeError(t, SleepUntil{At: "2026-12-11T00:00:00"}, nil, "RFC3339")
	requireNodeError(t, SleepUntil{At: "9999-12-31T23:59:59Z"}, nil, "too far in the future")
	requireNodeError(t, SleepUntil{At: "  "}, nil, "requires workflow runtime context")
}

func TestSleepUntilParksAtOffsetTime(t *testing.T) {
	_, offset := time.Now().Zone()
	shift := 6 * 3600
	if offset+shift > 14*3600 {
		shift = -6 * 3600
	}
	at := time.Now().Add(1200 * time.Millisecond).In(time.FixedZone("other", offset+shift)).Format(time.RFC3339Nano)
	g, err := (&graph.Builder{}).
		AddActor("hold", SleepUntil{At: at}, &graph.NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		SetEntry("hold", nil).
		SetExit("next", nil).
		Build("runtime-sleep-until")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := time.Now()
	var status string
	var events []graph.Event
	if err := g.LaunchContext(ctx, graph.Config{}).Range(func(event graph.Event) {
		events = append(events, event)
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if waited := time.Since(started); waited < time.Second || waited >= 2*time.Second {
		t.Fatalf("sleep until did not wait for %s: %s", at, waited)
	}
	var starts, ends int
	for _, event := range events {
		if objects.ValueTo[string](event.Meta["_executor"]) != "hold" {
			continue
		}
		switch event.Name {
		case graph.TaskStartEvent:
			starts++
		case graph.TaskEndEvent:
			ends++
		}
	}
	if starts != 2 || ends != 1 {
		t.Fatalf("unexpected sleep until execution: starts=%d ends=%d", starts, ends)
	}
}

func TestSleepUntilPastOrBlankDoesNotPark(t *testing.T) {
	past := time.Now().Add(-time.Hour).In(time.FixedZone("west", -10*3600)).Format(time.RFC3339Nano)
	for _, at := range []string{past, "", "  "} {
		g, err := (&graph.Builder{}).
			AddActor("hold", SleepUntil{At: at}, nil).
			SetEntry("hold", nil).
			SetExit("hold", nil).
			Build("runtime-sleep-until-open")
		if err != nil {
			t.Fatalf("build graph: %v", err)
		}
		started := time.Now()
		_, status, events := runRuntimeGraph(t, g, graph.Config{})
		if status != graph.RuntimeStatusCompleted {
			t.Fatalf("unexpected status for %q: %q", at, status)
		}
		if time.Since(started) >= 50*time.Millisecond {
			t.Fatalf("at %q parked: %s", at, time.Since(started))
		}
		var starts int
		for _, event := range events {
			if objects.ValueTo[string](event.Meta["_executor"]) == "hold" && event.Name == graph.TaskStartEvent {
				starts++
			}
		}
		if starts != 1 {
			t.Fatalf("at %q reentered the node: starts=%d", at, starts)
		}
	}
}

func TestSleepUntilInputOverridesConfig(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"at": objects.NewValue("")}, nil
		}, &graph.NodeOptions{Next: []string{"hold"}, Keymaps: map[string]map[string]string{
			"hold": {"at": "at"},
		}}).
		AddActor("hold", SleepUntil{At: time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)}, nil).
		SetEntry("source", nil).
		SetExit("hold", nil).
		Build("runtime-sleep-until-override")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	started := time.Now()
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %q", status)
	}
	if time.Since(started) >= 500*time.Millisecond {
		t.Fatalf("input did not override config at: %s", time.Since(started))
	}
}
