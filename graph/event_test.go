package graph

import (
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestRunEventsReturnIndependentMaps(t *testing.T) {
	pipe := objects.NewPipe[Event]()
	pipe.Push(Event{
		Name: "test",
		Data: map[string]*objects.Value{"value": objects.NewValue("original")},
		Meta: map[string]*objects.Value{"source": objects.NewValue("runtime")},
	})
	pipe.Push(Event{Name: EofEvent})
	run := &Run{rt: &runtime{eventPipe: pipe}}

	if err := run.Range(func(event Event) {
		if event.Name != "test" {
			return
		}
		event.Data["value"] = objects.NewValue("changed")
		delete(event.Meta, "source")
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}

	history := run.History()
	if got := objects.ValueTo[string](history[0].Data["value"]); got != "original" {
		t.Fatalf("Range callback changed event data: %q", got)
	}
	if got := objects.ValueTo[string](history[0].Meta["source"]); got != "runtime" {
		t.Fatalf("Range callback changed event meta: %q", got)
	}

	history[0].Data["value"] = objects.NewValue("changed again")
	delete(history[0].Meta, "source")
	history = run.History()
	if got := objects.ValueTo[string](history[0].Data["value"]); got != "original" {
		t.Fatalf("History result changed event data: %q", got)
	}
	if got := objects.ValueTo[string](history[0].Meta["source"]); got != "runtime" {
		t.Fatalf("History result changed event meta: %q", got)
	}
}
