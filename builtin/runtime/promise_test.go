package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestGetPromise(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("source", base.Const{Value: true}, &graph.NodeOptions{Next: []string{"sourceRouter"}}).
		AddRouter("sourceRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "worker", As: "job"},
				{Target: "promise", Payload: map[string]*objects.Value{"name": objects.NewValue("job")}, Await: []string{"job"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"worker", "promise"}}).
		AddActor("worker", base.Const{Value: "done"}, &graph.NodeOptions{Dock: true}).
		AddActor("promise", GetPromise{}, nil).
		SetEntry("source", nil).
		SetExit("promise", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	result, _ := output["result"].(map[string]any)
	if status != graph.RuntimeStatusCompleted || output["status"] != graph.PromiseCompleted || result["value"] != "done" || output["error"] != "" {
		t.Fatalf("unexpected result: status=%q output=%#v", status, output)
	}
	if id, _ := output["id"].(string); id == "" {
		t.Fatalf("promise id missing: %#v", output)
	}
}

func TestGetPromiseReturnsFailureState(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("source", base.Const{Value: true}, &graph.NodeOptions{Next: []string{"sourceRouter"}}).
		AddRouter("sourceRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "worker", Payload: map[string]*objects.Value{"condition": objects.NewValue(false)}, As: "job"},
				{Target: "promise", Payload: map[string]*objects.Value{"name": objects.NewValue("job")}, Await: []string{"job"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"worker", "promise"}}).
		AddActor("worker", base.Assert{Message: "worker failed"}, &graph.NodeOptions{Dock: true}).
		AddActor("promise", GetPromise{}, nil).
		SetEntry("source", nil).
		SetExit("promise", nil).
		AddAsync("sourceRouter", []string{"worker"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	errorText, _ := output["error"].(string)
	if status != graph.RuntimeStatusCompleted || output["status"] != graph.PromiseFailed || output["result"] != nil || !strings.Contains(errorText, "worker failed") {
		t.Fatalf("unexpected failed promise: status=%q output=%#v", status, output)
	}
}

func TestGetPromiseRejectsUnavailablePromise(t *testing.T) {
	requireNodeError(t, GetPromise{}, nil, "input \"name\" is required")
	requireNodeError(t, GetPromise{}, map[string]*objects.Value{"name": objects.NewValue(" ")}, "input \"name\" is required")
	requireNodeError(t, GetPromise{}, map[string]*objects.Value{"name": objects.NewValue("job")}, "requires workflow runtime context")
}

func TestGetPromisesReadsNamesInOrder(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("source", base.Const{Value: true}, &graph.NodeOptions{Next: []string{"sourceRouter"}}).
		AddRouter("sourceRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "first", Payload: map[string]*objects.Value{"value": objects.NewValue("a")}, As: "first"},
				{Target: "second", Payload: map[string]*objects.Value{"value": objects.NewValue("b")}, As: "second"},
				{Target: "promise", Payload: map[string]*objects.Value{"names": objects.NewValue([]string{"second", "first"})}, Await: []string{"first", "second"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"first", "second", "promise"}}).
		AddActor("first", base.Pass{}, &graph.NodeOptions{Dock: true}).
		AddActor("second", base.Pass{}, &graph.NodeOptions{Dock: true}).
		AddActor("promise", GetPromises{}, nil).
		SetEntry("source", nil).
		SetExit("promise", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	items, _ := output["result"].([]any)
	if status != graph.RuntimeStatusCompleted || len(items) != 2 {
		t.Fatalf("unexpected batch: status=%q output=%#v", status, output)
	}
	first, _ := items[0].(map[string]any)
	second, _ := items[1].(map[string]any)
	firstResult, _ := first["result"].(map[string]any)
	secondResult, _ := second["result"].(map[string]any)
	if first["status"] != graph.PromiseCompleted || firstResult["value"] != "b" || second["status"] != graph.PromiseCompleted || secondResult["value"] != "a" {
		t.Fatalf("batch order mismatch: %#v", items)
	}
	if id, _ := first["id"].(string); id == "" {
		t.Fatalf("promise id missing: %#v", items)
	}
}

func TestGetPromisesKeepsFailedPromise(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("source", base.Const{Value: true}, &graph.NodeOptions{Next: []string{"sourceRouter"}}).
		AddRouter("sourceRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "worker", Payload: map[string]*objects.Value{"condition": objects.NewValue(false)}, As: "job"},
				{Target: "promise", Payload: map[string]*objects.Value{"names": objects.NewValue([]string{"job"})}, Await: []string{"job"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"worker", "promise"}}).
		AddActor("worker", base.Assert{Message: "worker failed"}, &graph.NodeOptions{Dock: true}).
		AddActor("promise", GetPromises{}, nil).
		SetEntry("source", nil).
		SetExit("promise", nil).
		AddAsync("sourceRouter", []string{"worker"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	items, _ := output["result"].([]any)
	if status != graph.RuntimeStatusCompleted || len(items) != 1 {
		t.Fatalf("unexpected failed batch: status=%q output=%#v", status, output)
	}
	item, _ := items[0].(map[string]any)
	errorText, _ := item["error"].(string)
	if item["status"] != graph.PromiseFailed || item["result"] != nil || !strings.Contains(errorText, "worker failed") {
		t.Fatalf("failed promise was not returned: %#v", item)
	}
}

func TestGetPromisesEmptyNames(t *testing.T) {
	output, err := (GetPromises{}).Perform(context.Background(), map[string]*objects.Value{
		"names": objects.NewValue([]string{}),
	})
	if err != nil {
		t.Fatalf("empty names: %v", err)
	}
	if len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("empty names did not return an empty result: %#v", output)
	}
	output, err = (GetPromises{Names: []string{"job"}}).Perform(context.Background(), map[string]*objects.Value{
		"names": objects.NewValue([]string{}),
	})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("input did not override config names: output=%#v err=%v", output, err)
	}
}

func TestGetPromisesRejectsUnavailablePromise(t *testing.T) {
	output, err := (GetPromises{}).Perform(context.Background(), map[string]*objects.Value{"names": objects.NewValue("job")})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("wrong-type names: output=%#v err=%v", output, err)
	}
	requireNodeError(t, GetPromises{}, map[string]*objects.Value{"names": objects.NewValue([]string{" "})}, `input "names" item 0 requires a non-blank name`)
	requireNodeError(t, GetPromises{Names: []string{"job"}}, nil, "requires workflow runtime context")

	g, err := (&graph.Builder{}).
		AddActor("read", GetPromises{Names: []string{"missing"}}, nil).
		SetEntry("read", nil).
		SetExit("read", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusNodeFailed {
		t.Fatalf("missing promise status: %q", status)
	}
}
