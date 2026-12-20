package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestValidateIslandLoopsRejectsRequiredFlowCycle(t *testing.T) {
	builder := (&Builder{}).
		AddFuncActor("first", nil, &NodeOptions{Next: []string{"second"}}).
		AddFuncActor("second", nil, &NodeOptions{Next: []string{"first"}}).
		SetEntry("first", nil).
		SetExit("second", nil)

	_, err := builder.Build()
	if err == nil || !strings.Contains(err.Error(), "dead loop path") {
		t.Fatalf("expected required flow cycle error, got %v", err)
	}
}

func TestValidateIslandLoopsRejectsRequiredDependencyCycle(t *testing.T) {
	builder := (&Builder{}).
		AddFuncActor("first", nil, &NodeOptions{Next: []string{"second"}}).
		AddFuncActor("second", nil, &NodeOptions{Keymaps: map[string]map[string]string{"first": {"value": "value"}}}).
		SetEntry("first", nil).
		SetExit("second", nil)

	_, err := builder.Build()
	if err == nil || !strings.Contains(err.Error(), "dead loop depend") {
		t.Fatalf("expected required dependency cycle error, got %v", err)
	}
}

func TestValidateIslandLoopsAllowsConditionOnlyCycle(t *testing.T) {
	builder := (&Builder{}).
		AddFuncActor("first", nil, &NodeOptions{Next: []string{"second", "exit"}}).
		AddFuncRouter("second", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return nil, nil
			}
		})("", nil), &NodeOptions{Next: []string{"first"}}).
		AddFuncActor("exit", nil, nil).
		SetEntry("first", nil).
		SetExit("exit", nil)

	if _, err := builder.Build(); err != nil {
		t.Fatalf("condition-only cycle should not be a required dead loop: %v", err)
	}
}

func TestValidateIslandLoopsAllowsAsyncDockCycle(t *testing.T) {
	cycle := func(async bool) *Builder {
		builder := (&Builder{}).
			AddFuncActor("kick", nil, &NodeOptions{Next: []string{"worker", "exit"}}).
			AddFuncActor("worker", nil, &NodeOptions{Dock: true, Next: []string{"step"}}).
			AddFuncActor("step", nil, &NodeOptions{Next: []string{"worker"}}).
			AddFuncActor("exit", nil, nil).
			SetEntry("kick", nil).
			SetExit("exit", nil)
		if async {
			builder.AddAsync("step", []string{"worker"})
		}
		return builder
	}
	if _, err := cycle(true).Build(); err != nil {
		t.Fatalf("async edge should not form a same-frame cycle: %v", err)
	}
	_, err := cycle(false).Build()
	if err == nil || !strings.Contains(err.Error(), "dead loop path") {
		t.Fatalf("sync dock cycle should stay a required dead loop, got %v", err)
	}
}
