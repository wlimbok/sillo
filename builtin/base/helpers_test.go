package base

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func performNode(t *testing.T, node graph.Actor, input map[string]*objects.Value) map[string]*objects.Value {
	t.Helper()
	output, err := node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("perform node: %v", err)
	}
	return output
}

func routeInput(t *testing.T, router graph.Router, input map[string]*objects.Value) []graph.Route {
	t.Helper()
	routes, err := router.Select(context.Background(), input)
	if err != nil {
		t.Fatalf("route input: %v", err)
	}
	return routes
}

func requireRouterError(t *testing.T, router graph.Router, input map[string]*objects.Value) {
	t.Helper()
	if _, err := router.Select(context.Background(), input); err == nil {
		t.Fatal("expected router error")
	}
}

func requireNodeError(t *testing.T, node graph.Actor, input map[string]*objects.Value, contains string) {
	t.Helper()
	_, err := node.Perform(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), contains) {
		t.Fatalf("unexpected error: got=%v want containing %q", err, contains)
	}
}
