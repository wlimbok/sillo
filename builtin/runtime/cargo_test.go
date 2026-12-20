package runtime

import (
	"context"
	"testing"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestCargoNodesShareCurrentFrameState(t *testing.T) {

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
	next("_entry", []string{"set"}...)
	next("set", []string{"get"}...)
	keymap("_entry", "get", map[string]string{"key": "key"})

	g, err := (&graph.Builder{}).
		AddActor("set", SetCargo{}, optionsFor("set", nil)).
		AddActor("get", GetCargo{}, optionsFor("get", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("get", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"key":   objects.NewValue("state"),
		"value": objects.NewValue(map[string]any{"ready": true}),
	}})
	value, _ := output["value"].(map[string]any)
	if status != graph.RuntimeStatusCompleted || output["exists"] != true || value["ready"] != true {
		t.Fatalf("unexpected cargo result: status=%q output=%#v", status, output)
	}
}

func TestGetCargoReturnsMissingState(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("get", GetCargo{}, nil).
		SetEntry("get", nil).
		SetExit("get", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{"key": objects.NewValue("missing")}})
	if status != graph.RuntimeStatusCompleted || output["exists"] != false || output["value"] != nil {
		t.Fatalf("unexpected missing cargo: status=%q output=%#v", status, output)
	}
}

func TestCargoIsFrameLocal(t *testing.T) {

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
	next("_entry", []string{"set"}...)
	next("set", []string{"launch"}...)
	next("promise", []string{"mainGet"}...)
	next("mainGet", []string{"collect"}...)
	keymap("_entry", "mainGet", map[string]string{"key": "key"})
	keymap("promise", "collect", map[string]string{"result": "child"})

	g, err := (&graph.Builder{}).
		AddActor("set", SetCargo{}, optionsFor("set", nil)).
		AddActor("launch", base.Const{Value: true}, optionsFor("launch", &graph.NodeOptions{Next: []string{"launchRouter"}})).
		AddRouter("launchRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "childGet", Payload: map[string]*objects.Value{"key": objects.NewValue("state")}, As: "child"},
				{Target: "promise", Payload: map[string]*objects.Value{"name": objects.NewValue("child")}, Await: []string{"child"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"childGet", "promise"}}).
		AddActor("childGet", GetCargo{}, optionsFor("childGet", &graph.NodeOptions{Dock: true})).
		AddActor("promise", GetPromise{}, optionsFor("promise", nil)).
		AddActor("mainGet", GetCargo{}, optionsFor("mainGet", nil)).
		AddActor("collect", base.Pass{}, optionsFor("collect", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("collect", nil).
		AddAsync("launchRouter", []string{"childGet"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"key":   objects.NewValue("state"),
		"value": objects.NewValue("main"),
	}})
	child, _ := output["child"].(map[string]any)
	if status != graph.RuntimeStatusCompleted || output["exists"] != true || output["value"] != "main" || child["exists"] != false || child["value"] != nil {
		t.Fatalf("unexpected frame cargo: status=%q output=%#v", status, output)
	}
}

func TestSetCargoAcceptsNull(t *testing.T) {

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
	next("_entry", []string{"set"}...)
	next("set", []string{"get"}...)
	keymap("_entry", "get", map[string]string{"key": "key"})

	g, err := (&graph.Builder{}).
		AddActor("set", SetCargo{}, optionsFor("set", nil)).
		AddActor("get", GetCargo{}, optionsFor("get", nil)).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		SetExit("get", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"key":   objects.NewValue("nullable"),
		"value": objects.NewValue(nil),
	}})
	if status != graph.RuntimeStatusCompleted || output["exists"] != true || output["value"] != nil {
		t.Fatalf("unexpected null cargo: status=%q output=%#v", status, output)
	}
}

func TestCargoNodesValidateInputs(t *testing.T) {
	requireNodeError(t, GetCargo{}, nil, "input \"key\" is required")
	requireNodeError(t, GetCargo{}, map[string]*objects.Value{"key": objects.NewValue(" ")}, "input \"key\" is required")
	requireNodeError(t, SetCargo{}, map[string]*objects.Value{"key": objects.NewValue("state")}, "requires workflow runtime context")
}

func TestGetCargosReadsKeysInOrder(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("seed", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			if err := sp.SetCargo("a", objects.NewValue("alpha")); err != nil {
				return nil, err
			}
			if err := sp.SetCargo("b", objects.NewValue("beta")); err != nil {
				return nil, err
			}
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"read"}}).
		AddActor("read", GetCargos{Keys: []string{"b", "missing", "a"}}, nil).
		SetEntry("seed", nil).
		SetExit("read", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	items, _ := output["result"].([]any)
	if status != graph.RuntimeStatusCompleted || len(items) != 3 {
		t.Fatalf("unexpected cargos: status=%q output=%#v", status, output)
	}
	first, _ := items[0].(map[string]any)
	missing, _ := items[1].(map[string]any)
	second, _ := items[2].(map[string]any)
	if first["exists"] != true || first["value"] != "beta" || missing["exists"] != false || missing["value"] != nil || second["exists"] != true || second["value"] != "alpha" {
		t.Fatalf("cargo order mismatch: %#v", items)
	}
}

func TestGetCargosEmptyAndRejects(t *testing.T) {
	output, err := (GetCargos{Keys: []string{"a"}}).Perform(context.Background(), map[string]*objects.Value{
		"keys": objects.NewValue([]string{}),
	})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("empty keys: output=%#v err=%v", output, err)
	}
	output, err = (GetCargos{}).Perform(context.Background(), map[string]*objects.Value{"keys": objects.NewValue("a")})
	if err != nil || len(objects.ValueTo[[]any](output["result"])) != 0 {
		t.Fatalf("wrong-type keys: output=%#v err=%v", output, err)
	}
	requireNodeError(t, GetCargos{}, map[string]*objects.Value{"keys": objects.NewValue([]string{" "})}, `input "keys" item 0 requires a non-blank key`)
	requireNodeError(t, GetCargos{Keys: []string{"a"}}, nil, "requires workflow runtime context")
}
