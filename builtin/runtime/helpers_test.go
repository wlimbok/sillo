package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func requireNodeError(t *testing.T, node graph.Actor, input map[string]*objects.Value, want string) {
	t.Helper()
	_, err := node.Perform(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected error containing %q, got %v", want, err)
	}
}

func runRuntimeGraph(t *testing.T, g *graph.Graph, config graph.Config) (map[string]any, string, []graph.Event) {
	t.Helper()
	var output map[string]any
	var status string
	var events []graph.Event
	if err := g.Launch(config).Range(func(event graph.Event) {
		events = append(events, event)
		switch event.Name {
		case graph.EndEvent:
			output = objects.ValueTo[map[string]any](event.Data["output"])
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range events: %v", err)
	}
	return output, status, events
}
