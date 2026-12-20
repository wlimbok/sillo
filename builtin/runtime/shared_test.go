package runtime

import (
	"context"
	"testing"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestSharedNodesGetAndSet(t *testing.T) {

	nodeOptions := map[string]*graph.NodeOptions{}
	ensureOptions := func(name string) *graph.NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &graph.NodeOptions{}
		}
		return nodeOptions[name]
	}
	next := func(name string, targets ...string) {
		options := ensureOptions(name)
		options.Next = append(options.Next, targets...)
	}
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
	}
	optionsFor := func(name string, options *graph.NodeOptions) *graph.NodeOptions {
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
	next("initial", []string{"replacement"}...)
	next("replacement", []string{"replace"}...)
	next("replace", []string{"key"}...)
	next("key", []string{"get"}...)
	keymap("key", "get", map[string]string{"value": "key"})

	g, err := (&graph.Builder{}).
		AddActor("initial", SetShared{}, optionsFor("initial", nil)).
		AddFuncActor("replacement", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"key": objects.NewValue("total"), "value": objects.NewValue(10)}, nil
		}, optionsFor("replacement", nil)).
		AddActor("replace", SetShared{}, optionsFor("replace", nil)).
		AddActor("key", base.Const{Value: "total"}, optionsFor("key", nil)).
		AddActor("get", GetOneShared{}, optionsFor("get", nil)).
		SetEntry("initial", nil).
		SetExit("get", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"key": objects.NewValue("total"), "value": objects.NewValue(1),
	}})
	if status != graph.RuntimeStatusCompleted || output["value"] != float64(10) || output["exists"] != true {
		t.Fatalf("unexpected shared result: status=%q output=%#v", status, output)
	}
}

func TestSharedNodesValidateInputs(t *testing.T) {
	requireNodeError(t, GetOneShared{}, nil, "input \"key\" is required")
	requireNodeError(t, SetShared{}, nil, "input \"key\" is required")
	requireNodeError(t, SetShared{}, map[string]*objects.Value{"key": objects.NewValue(" ")}, "input \"key\" is required")
	requireNodeError(t, SetShared{}, map[string]*objects.Value{"key": objects.NewValue("total")}, "requires workflow runtime context")
	if _, err := (DeleteShared{}).Perform(context.Background(), map[string]*objects.Value{"keys": objects.NewValue("task")}); err != nil {
		t.Fatalf("wrong-type keys: %v", err)
	}
	requireNodeError(t, DeleteShared{Keys: []string{"task"}}, nil, "requires workflow runtime context")
	if _, err := (DeleteShared{}).Perform(context.Background(), nil); err != nil {
		t.Fatalf("omitted keys: %v", err)
	}
	if _, err := (DeleteShared{}).Perform(context.Background(), map[string]*objects.Value{"keys": objects.NewValue([]string{})}); err != nil {
		t.Fatalf("empty keys: %v", err)
	}
}

func TestDeleteSharedRemovesKeyAndIgnoresMissing(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("set", SetShared{Key: "task", Value: "write"}, &graph.NodeOptions{Next: []string{"keep"}}).
		AddActor("keep", SetShared{Key: "kept", Value: "stay"}, &graph.NodeOptions{Next: []string{"drop"}}).
		AddActor("drop", DeleteShared{Keys: []string{" ", "missing", "task"}}, &graph.NodeOptions{Next: []string{"get"}}).
		AddActor("get", GetShared{Keys: []string{"task", "kept"}}, nil).
		SetEntry("set", nil).
		SetExit("get", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	items, _ := output["result"].([]any)
	if status != graph.RuntimeStatusCompleted || len(items) != 2 {
		t.Fatalf("unexpected delete result: status=%q output=%#v", status, output)
	}
	task := items[0].(map[string]any)
	kept := items[1].(map[string]any)
	if task["exists"] != false || kept["exists"] != true || kept["value"] != "stay" {
		t.Fatalf("unexpected delete result: %#v", items)
	}
}

func TestGetSharedReadsKeysInOrder(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("seed", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			if err := sp.SetShared("a", objects.NewValue("alpha")); err != nil {
				return nil, err
			}
			if err := sp.SetShared("b", objects.NewValue("beta")); err != nil {
				return nil, err
			}
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"read"}}).
		AddActor("read", GetShared{Keys: []string{"b", "missing", "a"}}, nil).
		SetEntry("seed", nil).
		SetExit("read", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	items, _ := output["result"].([]any)
	if status != graph.RuntimeStatusCompleted || len(items) != 3 {
		t.Fatalf("unexpected shared values: status=%q output=%#v", status, output)
	}
	first, _ := items[0].(map[string]any)
	missing, _ := items[1].(map[string]any)
	second, _ := items[2].(map[string]any)
	if first["exists"] != true || first["value"] != "beta" || missing["exists"] != false || missing["value"] != nil || second["exists"] != true || second["value"] != "alpha" {
		t.Fatalf("shared order mismatch: %#v", items)
	}
}

func TestGetSharedEmptyAndRejects(t *testing.T) {
	output, err := (GetShared{Keys: []string{"a"}}).Perform(context.Background(), map[string]*objects.Value{
		"keys": objects.NewValue([]string{}),
	})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("empty keys: output=%#v err=%v", output, err)
	}
	output, err = (GetShared{}).Perform(context.Background(), map[string]*objects.Value{"keys": objects.NewValue("a")})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("wrong-type keys: output=%#v err=%v", output, err)
	}
	requireNodeError(t, GetShared{}, map[string]*objects.Value{"keys": objects.NewValue([]string{" "})}, `input "keys" item 0 requires a non-blank key`)
	requireNodeError(t, GetShared{Keys: []string{"a"}}, nil, "requires workflow runtime context")
}
