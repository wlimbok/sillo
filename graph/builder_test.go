package graph

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/objects"
)

func runTestRouter(t *testing.T, router any, input map[string]*objects.Value) ([]Route, error) {
	t.Helper()
	switch router := router.(type) {
	case Router:
		return router.Select(context.Background(), input)
	case RouterFunc:
		return router(context.Background(), input)
	default:
		t.Fatalf("unsupported router type: %T", router)
		return nil, nil
	}
}

func TestBuilderAddFuncRouter(t *testing.T) {
	called := false
	g, err := (&Builder{}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		AddFuncRouter("source", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			called = true
			return []Route{{Target: "next"}}, nil
		}, &NodeOptions{Next: []string{"next"}}).
		SetEntry("source", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["source"].edgeOut["next"]&CONDITIONEDGE == 0 {
		t.Fatalf("router node did not add condition edge: %#v", g.nodes["source"].edgeOut)
	}
	routes, err := runTestRouter(t, g.nodes["source"].router, nil)
	if err != nil {
		t.Fatalf("run router: %v", err)
	}
	if !called || len(routes) != 1 || routes[0].Target != "next" {
		t.Fatalf("unexpected routes: called=%v routes=%#v", called, routes)
	}
}

func TestBuilderRouterNextUsesConditionEdge(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncRouter("source", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return []Route{{Target: "next"}}, nil
		}, &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", nil, nil).
		SetEntry("source", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["source"].edgeOut["next"] != CONDITIONEDGE {
		t.Fatalf("router next is not condition edge: %#v", g.nodes["source"].edgeOut)
	}
}

func TestBuilderRejectsInvalidTerminalConfiguration(t *testing.T) {
	for _, tt := range []struct {
		name  string
		build func(*Builder) *Builder
		want  string
	}{
		{
			name: "empty entry",
			build: func(builder *Builder) *Builder {
				return builder.SetEntry("", nil)
			},
			want: "entry cannot be empty",
		},
		{
			name: "duplicate entry",
			build: func(builder *Builder) *Builder {
				return builder.SetEntry("node", nil).SetEntry("other", nil)
			},
			want: "entry already set: node",
		},
		{
			name: "empty exit",
			build: func(builder *Builder) *Builder {
				return builder.SetExit("", nil)
			},
			want: "exit cannot be empty",
		},
		{
			name: "duplicate exit",
			build: func(builder *Builder) *Builder {
				return builder.SetExit("node", nil).SetExit("other", nil)
			},
			want: "exit already set: node",
		},
		{
			name: "router exit",
			build: func(builder *Builder) *Builder {
				return builder.AddFuncRouter("router", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					return nil, nil
				}, nil).SetExit("router", nil)
			},
			want: "exit cannot be router: router",
		},
		{
			name: "deferred router exit",
			build: func(builder *Builder) *Builder {
				return builder.SetExit("router", nil).AddFuncRouter("router", func(context.Context, map[string]*objects.Value) ([]Route, error) {
					return nil, nil
				}, nil)
			},
			want: "exit cannot be router: router",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.build((&Builder{}).AddFuncActor("node", nil, nil)).Build()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestBuilderAllowsNilRouterExit(t *testing.T) {
	_, err := (&Builder{}).
		AddFuncRouter("node", nil, nil).
		SetEntry("node", nil).
		SetExit("node", nil).
		Build()
	if err != nil {
		t.Fatalf("nil router exit should be treated as passthrough node: %v", err)
	}
}

func TestBuilderAllowsEdgeAndKeymapBeforeNodes(t *testing.T) {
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
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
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
	next("source", []string{"target"}...)
	keymap("source", "target", map[string]string{"value": "input"})

	g, err := (&Builder{}).
		SetEntry("source", nil).
		SetExit("target", nil).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("ok")}, nil
		}, optionsFor("source", nil)).
		AddFuncActor("target", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return input, nil
		}, optionsFor("target", nil)).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes[START].edgeOut["source"]&COMMONEDGE == 0 || g.nodes["source"].edgeOut["target"]&COMMONEDGE == 0 {
		t.Fatalf("edges were not finalized: %#v %#v", g.nodes[START].edgeOut, g.nodes["source"].edgeOut)
	}
	if got := g.nodes["target"].kmaps["source"]["value"]; got != "input" {
		t.Fatalf("keymap was not finalized: %#v", g.nodes["target"].kmaps)
	}
}

func TestBuilderEntryExitKeymaps(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("entry", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"internal": input["value"]}, nil
		}, nil).
		SetEntry("entry", map[string]string{"external": "value"}).
		SetExit("entry", map[string]string{"internal": "public"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if got := g.nodes["entry"].kmaps[START]["external"]; got != "value" {
		t.Fatalf("entry keymap was not finalized: %#v", g.nodes["entry"].kmaps)
	}
	if got := g.nodes[END].kmaps["entry"]["internal"]; got != "public" {
		t.Fatalf("exit keymap was not finalized: %#v", g.nodes[END].kmaps)
	}
	var output map[string]*objects.Value
	if err := g.Launch(Config{Input: map[string]*objects.Value{"external": objects.NewValue("ok")}}).Range(func(event Event) {
		if event.Name == EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
	}); err != nil {
		t.Fatalf("run graph: %v", err)
	}
	if got := objects.ValueTo[string](output["public"]); got != "ok" {
		t.Fatalf("unexpected terminal output: %q", got)
	}
}

func TestBuilderRejectsReservedNextReferences(t *testing.T) {
	for _, target := range []string{START, END} {
		t.Run(target, func(t *testing.T) {
			_, err := (&Builder{}).
				AddFuncActor("source", nil, &NodeOptions{Next: []string{target}}).
				SetEntry("source", nil).
				Build()
			if err == nil || !strings.Contains(err.Error(), "reserved node reference") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestBuilderRejectsDeferredMissingNodeReferences(t *testing.T) {
	for _, tt := range []struct {
		name  string
		build func() (*Graph, error)
	}{
		{
			name: "edge",
			build: func() (*Graph, error) {
				return (&Builder{}).
					SetEntry("missing", nil).
					Build()
			},
		},
		{
			name: "keymap",
			build: func() (*Graph, error) {

				nodeOptions := map[string]*NodeOptions{}
				ensureOptions := func(name string) *NodeOptions {
					if nodeOptions[name] == nil {
						nodeOptions[name] = &NodeOptions{}
					}
					return nodeOptions[name]
				}
				keymap := func(from, to string, mapping map[string]string) {
					options := ensureOptions(from)
					if options.Keymaps == nil {
						options.Keymaps = map[string]map[string]string{}
					}
					options.Keymaps[to] = mapping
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
				keymap("source", "missing", map[string]string{"value": "value"})

				return (&Builder{}).
					SetEntry("source", nil).
					AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
						return nil, nil
					}, optionsFor("source", nil)).
					Build()
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.build()
			if err == nil || !strings.Contains(err.Error(), "nodes not exist") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestBuilderAllowsDockMultipleTriggerSources(t *testing.T) {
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
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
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
	next("_entry", []string{"a", "b"}...)
	next("a", []string{"dock", "_exit"}...)
	next("b", []string{"dock", "_exit"}...)
	keymap("a", "dock", map[string]string{"source": "source"})
	keymap("b", "dock", map[string]string{"source": "source"})

	_, err := (&Builder{}).
		AddFuncActor("a", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue("a")}, nil
		}, optionsFor("a", nil)).
		AddFuncActor("b", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"source": objects.NewValue("b")}, nil
		}, optionsFor("b", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddActor("_entry", nil, optionsFor("_entry", nil)).
		SetEntry("_entry", nil).
		AddActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("dock should allow multiple trigger sources with trigger edges: %v", err)
	}
}

func TestBuilderAllowsDockTriggerSourceOutsideStaticParentIsland(t *testing.T) {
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
	next("main", []string{"outerDock", "targetDock"}...)
	next("outerDock", []string{"inner"}...)
	next("inner", []string{"targetDock"}...)

	_, err := (&Builder{}).
		AddFuncActor("main", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("main", nil)).
		AddFuncActor("outerDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("outerDock", &NodeOptions{Dock: true})).
		AddFuncActor("inner", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("inner", nil)).
		AddFuncActor("targetDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("targetDock", &NodeOptions{Dock: true})).
		SetEntry("main", nil).
		SetExit("main", nil).
		Build()
	if err != nil {
		t.Fatalf("dock should allow trigger source outside its first static parent island: %v", err)
	}
}

func TestBuilderRejectsDockPureExternalKeymap(t *testing.T) {
	nodeOptions := map[string]*NodeOptions{}
	ensureOptions := func(name string) *NodeOptions {
		if nodeOptions[name] == nil {
			nodeOptions[name] = &NodeOptions{}
		}
		return nodeOptions[name]
	}
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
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
	keymap("source", "dock", map[string]string{"value": "value"})

	_, err := (&Builder{}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("source", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		SetEntry("source", nil).
		SetExit("source", nil).
		Build()
	if err == nil {
		t.Fatal("expected pure external keymap to dock without trigger edge to fail")
	}
}

func TestBuilderIncludesDockKeymapDependenciesOutsideFlow(t *testing.T) {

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
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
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
	next("kick", []string{"dock"}...)
	next("dock", []string{"worker"}...)
	keymap("source", "worker", map[string]string{"value": "value"})

	g, err := (&Builder{}).
		AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("kick", nil)).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("data")}, nil
		}, optionsFor("source", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("worker", nil)).
		SetEntry("kick", nil).
		SetExit("kick", nil).
		Build()
	if err != nil {
		t.Fatalf("dock should include internal keymap dependency: %v", err)
	}
	if _, exists := g.islands["dock"].nodes["source"]; !exists {
		t.Fatalf("keymap dependency not included in dock nodes: %#v", g.islands["dock"].nodes)
	}
	if _, exists := g.islands["dock"].flowNodes["source"]; exists {
		t.Fatalf("keymap dependency leaked into dock flow nodes: %#v", g.islands["dock"].flowNodes)
	}
}

func TestBuilderRejectsDockKeymapDependencyFromAncestor(t *testing.T) {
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
	keymap := func(from, to string, mapping map[string]string) {
		options := ensureOptions(from)
		if options.Keymaps == nil {
			options.Keymaps = map[string]map[string]string{}
		}
		options.Keymaps[to] = mapping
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
	next("parent", []string{"dock"}...)
	next("dock", []string{"worker"}...)
	keymap("parent", "worker", map[string]string{"value": "value"})

	_, err := (&Builder{}).
		AddFuncActor("parent", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("parent")}, nil
		}, optionsFor("parent", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("worker", nil)).
		SetEntry("parent", nil).
		SetExit("parent", nil).
		Build()
	if err == nil {
		t.Fatal("expected ancestor keymap dependency into dock internals to fail")
	}
}

func TestBuilderAllowsSiblingDocksToShareOrdinaryNode(t *testing.T) {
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
	next("kick", []string{"leftDock", "rightDock"}...)
	next("leftDock", []string{"shared"}...)
	next("rightDock", []string{"shared"}...)

	_, err := (&Builder{}).
		AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("kick", nil)).
		AddFuncActor("leftDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("leftDock", &NodeOptions{Dock: true})).
		AddFuncActor("rightDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("rightDock", &NodeOptions{Dock: true})).
		AddFuncActor("shared", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("shared", nil)).
		SetEntry("kick", nil).
		SetExit("kick", nil).
		Build()
	if err != nil {
		t.Fatalf("sibling docks should share ordinary nodes: %v", err)
	}
}
func TestComponentValidateReportsIslandError(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"a"}}).
		AddFuncActor("a", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Next: []string{"b"}}).
		AddFuncActor("b", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Next: []string{"a"}}).
		SetRoot("dock")
	err := component.Validate()
	if err == nil || !strings.Contains(err.Error(), "dead loop path") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestComponentValidateAllowsIndependentDock(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("root", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true}).
		AddFuncActor("localDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		SetRoot("root")
	if err := component.Validate(); err != nil {
		t.Fatalf("component with independent dock should be valid: %v", err)
	}
}

func TestComponentValidateReportsIndependentDockIslandError(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("root", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true}).
		AddFuncActor("localDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"a"}}).
		AddFuncActor("a", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Next: []string{"b"}}).
		AddFuncActor("b", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Next: []string{"a"}}).
		SetRoot("root")
	err := component.Validate()
	if err == nil || !strings.Contains(err.Error(), "dead loop path") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestBuilderAddComponentExpandsInCurrentBuilder(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		SetRoot("dock")

	b := (&Builder{}).
		AddComponent("workerComponent", func() (*Component, error) { return component, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"workerComponent"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil)
	g, err := b.Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if _, exists := g.nodes["workerComponent"]; !exists {
		t.Fatalf("component dock node not found: %#v", g.nodes)
	}
	if _, exists := g.nodes["workerComponent@worker"]; !exists {
		t.Fatalf("component worker node not found: %#v", g.nodes)
	}
	if _, exists := g.nodes["dock"]; exists {
		t.Fatalf("local dock name leaked into graph: %#v", g.nodes)
	}
	if _, exists := g.nodes["worker"]; exists {
		t.Fatalf("local worker name leaked into graph: %#v", g.nodes)
	}
	if _, exists := g.nodes["workerComponent"].edgeOut["workerComponent@worker"]; !exists {
		t.Fatalf("component edge was not remapped: %#v", g.nodes["workerComponent"].edgeOut)
	}
}

func TestComponentAddComponentExpandsIntoParent(t *testing.T) {
	inner := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		SetRoot("dock")
	outer := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"inner"}}).
		AddComponent("inner", func() (*Component, error) { return inner, nil }).
		SetRoot("dock")

	g, err := (&Builder{}).
		AddComponent("box", func() (*Component, error) { return outer, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"box"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	for _, name := range []string{"box", "box@inner", "box@inner@worker"} {
		if _, exists := g.nodes[name]; !exists {
			t.Fatalf("expanded node %s not found: %#v", name, g.nodes)
		}
	}
	if _, exists := g.nodes["box"].edgeOut["box@inner"]; !exists {
		t.Fatalf("nested component edge was not remapped: %#v", g.nodes["box"].edgeOut)
	}
}

func TestBuilderAddComponentRouteRemapsTarget(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		AddFuncRouter("dock", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return []Route{{Target: "worker"}}, nil
		}, &NodeOptions{Dock: true, Next: []string{"worker"}}).
		SetRoot("dock")

	g, err := (&Builder{}).
		AddComponent("workerComponent", func() (*Component, error) { return component, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"workerComponent"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	routes, err := runTestRouter(t, g.nodes["workerComponent"].router, nil)
	if err != nil {
		t.Fatalf("run component route router: %v", err)
	}
	if len(routes) != 1 || routes[0].Target != "workerComponent@worker" || g.nodes["workerComponent"].edgeOut["workerComponent@worker"]&CONDITIONEDGE == 0 {
		t.Fatalf("component route was not remapped: routes=%#v edges=%#v", routes, g.nodes["workerComponent"].edgeOut)
	}
}
func TestBuilderRejectsExternalComponentInternalNodeReference(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &NodeOptions{Dock: true, Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, nil).
		SetRoot("dock")
	for _, tt := range []struct {
		name   string
		mutate func(*Builder)
	}{
		{
			name: "edge",
			mutate: func(b *Builder) {
				b.AddFuncActor("outside", nil, &NodeOptions{Next: []string{"workerComponent@worker"}})
			},
		},
		{
			name: "keymap",
			mutate: func(b *Builder) {
				b.AddFuncActor("outside", nil, &NodeOptions{Keymaps: map[string]map[string]string{"workerComponent@worker": {"value": "value"}}})
			},
		},
		{
			name: "async",
			mutate: func(b *Builder) {
				b.AddAsync("outside", []string{"workerComponent@worker"})
			},
		},
		{
			name: "async book",
			mutate: func(b *Builder) {
				b.SetAsyncBook(map[string][]string{"outside": []string{"workerComponent@worker"}})
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			b := (&Builder{}).
				AddFuncActor("outside", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return nil, nil
				}, nil).
				AddComponent("workerComponent", func() (*Component, error) { return component, nil })
			tt.mutate(b)
			if b.err == nil {
				t.Fatal("expected external component internal node reference to fail")
			}
		})
	}
}

func TestBuilderBuildsAsyncBook(t *testing.T) {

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
	next("kick", []string{"dock", "otherDock"}...)

	g, err := (&Builder{}).
		AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("kick", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncActor("otherDock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("otherDock", &NodeOptions{Dock: true})).
		SetEntry("kick", nil).
		SetExit("kick", nil).
		SetAsyncBook(map[string][]string{"kick": []string{"dock", "dock"}}).
		AddAsync("kick", []string{"otherDock", "otherDock"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if got := g.asyncBook["kick"]; len(got) != 2 || got[0] != "dock" || got[1] != "otherDock" {
		t.Fatalf("unexpected async book: %#v", g.asyncBook)
	}
}

func TestBuilderRejectsInvalidAsyncBook(t *testing.T) {
	base := func() *Builder {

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
		next("kick", []string{"dock", "plain"}...)

		return (&Builder{}).
			AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
				return nil, nil
			}, optionsFor("kick", nil)).
			AddFuncActor("plain", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
				return nil, nil
			}, optionsFor("plain", nil)).
			AddFuncRouter("dock", func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "worker"}}, nil
			}, optionsFor("dock", &NodeOptions{Dock: true, Next: []string{"worker"}})).
			AddFuncRouter("worker", func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "dock"}}, nil
			}, optionsFor("worker", &NodeOptions{Next: []string{"dock"}})).
			SetEntry("kick", nil).
			SetExit("kick", nil)

	}
	for _, tt := range []struct {
		name  string
		build func() (*Graph, error)
	}{
		{
			name: "target is ordinary",
			build: func() (*Graph, error) {
				return base().AddAsync("kick", []string{"plain"}).Build()
			},
		},
		{
			name: "edge missing",
			build: func() (*Graph, error) {
				return base().AddAsync("plain", []string{"dock"}).Build()
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.build(); err == nil {
				t.Fatal("expected async book build to fail")
			}
		})
	}
}

func TestBuilderRejectsCommonLoopInsideDockIsland(t *testing.T) {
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
	next("kick", []string{"dock"}...)
	next("dock", []string{"left"}...)
	next("left", []string{"right"}...)
	next("right", []string{"left"}...)

	_, err := (&Builder{}).
		AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("kick", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncActor("left", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("left", nil)).
		AddFuncActor("right", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("right", nil)).
		SetEntry("kick", nil).
		SetExit("kick", nil).
		Build()
	if err == nil {
		t.Fatal("expected common loop inside dock island to fail")
	}
}

func TestBuilderAllowsConditionLoopInsideDockIsland(t *testing.T) {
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
	next("kick", []string{"dock"}...)
	next("dock", []string{"worker"}...)

	_, err := (&Builder{}).
		AddFuncActor("kick", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("kick", nil)).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, optionsFor("dock", &NodeOptions{Dock: true})).
		AddFuncRouter("worker", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return nil, nil
		}, optionsFor("worker", &NodeOptions{Next: []string{"dock"}})).
		SetEntry("kick", nil).
		SetExit("kick", nil).
		Build()
	if err != nil {
		t.Fatalf("condition loop inside dock island should be allowed: %v", err)
	}
}
