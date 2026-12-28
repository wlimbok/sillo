package graph

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wlimbok/sillo/objects"
)

type returnedErrorNode struct{}

func (returnedErrorNode) Perform(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
	return map[string]*objects.Value{"leaked": objects.NewValue(true)}, errors.New("node returned error")
}

func TestBuilderNilActorsPassThroughInput(t *testing.T) {
	var node Actor
	var fn ActorFunc
	var subgraph *Graph
	tests := []struct {
		name string
		add  func(*Builder) *Builder
	}{
		{name: "node", add: func(builder *Builder) *Builder {
			return builder.AddActor("pass", node, nil)
		}},
		{name: "func", add: func(builder *Builder) *Builder {
			return builder.AddFuncActor("pass", fn, nil)
		}},
		{name: "graph", add: func(builder *Builder) *Builder {
			return builder.AddGraphActor("pass", func() (*Graph, error) { return subgraph, nil }, nil)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			g, err := test.add(&Builder{}).
				SetEntry("pass", nil).
				SetExit("pass", nil).
				Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			var output map[string]*objects.Value
			status := ""
			_ = g.Launch(Config{Input: map[string]*objects.Value{"value": objects.NewValue("input")}}).Range(func(event Event) {
				if event.Name == EndEvent {
					output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
				}
				if event.Name == EofEvent {
					status = objects.ValueTo[string](event.Data["status"])
				}
			})
			if status != RuntimeStatusCompleted || objects.ValueTo[string](output["value"]) != "input" {
				t.Fatalf("nil actor did not pass through input: status=%q output=%#v", status, output)
			}
		})
	}
}

func TestReturnedNodeAndFuncErrorsFailWithoutCommittingOutput(t *testing.T) {
	for _, test := range []struct {
		name string
		add  func(*Builder) *Builder
	}{
		{name: "node", add: func(builder *Builder) *Builder {
			return builder.AddActor("fail", returnedErrorNode{}, &NodeOptions{Next: []string{"next"}})
		}},
		{name: "func", add: func(builder *Builder) *Builder {
			return builder.AddFuncActor("fail", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
				return map[string]*objects.Value{"leaked": objects.NewValue(true)}, errors.New("func returned error")
			}, &NodeOptions{Next: []string{"next"}})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var downstream atomic.Bool
			builder := test.add(&Builder{})
			g, err := builder.
				AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					downstream.Store(true)
					return nil, nil
				}, nil).
				SetEntry("fail", nil).
				SetExit("next", nil).
				Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			run := g.Launch(Config{})
			if status := runStatus(run); status != RuntimeStatusNodeFailed || downstream.Load() {
				t.Fatalf("unexpected returned error result: status=%q downstream=%v", status, downstream.Load())
			}
			if run.rt.Shared["leaked"] != nil {
				t.Fatalf("failed callback output was committed: %#v", run.rt.Shared["leaked"])
			}
		})
	}
}

func TestSpiritNodeNameIdentifiesNodeAndRouterAuthor(t *testing.T) {
	nodeName := ""
	routerName := ""
	g, err := (&Builder{}).
		AddFuncActor("source", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			nodeName = GetSpirit(ctx).NodeName()
			return input, nil
		}, &NodeOptions{Next: []string{"sourceRouter"}}).
		AddFuncRouter("sourceRouter", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(ctx context.Context, input map[string]*objects.Value) ([]Route, error) {
				routerName = GetSpirit(ctx).NodeName()
				return []Route{{Target: "_exit"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"_exit"}}).
		SetEntry("source", nil).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if status := runStatus(g.Launch(Config{})); status != RuntimeStatusCompleted {
		t.Fatalf("unexpected status: %s", status)
	}
	if nodeName != "source" || routerName != "sourceRouter" {
		t.Fatalf("unexpected spirit node names: node=%q router=%q", nodeName, routerName)
	}
}

func TestSpiritInvokeRunsGraphNode(t *testing.T) {
	predicate, err := (&Builder{}).
		AddFuncActor("check", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue(objects.ValueTo[string](input["value"]) == "expected")}, nil
		}, nil).
		SetEntry("check", nil).
		SetExit("check", nil).
		Build()
	if err != nil {
		t.Fatalf("build predicate graph: %v", err)
	}
	g, err := (&Builder{}).
		AddGraphActor("isExpected", func() (*Graph, error) { return predicate, nil }, nil).
		AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return GetSpirit(ctx).Invoke(ctx, "isExpected", input)
		}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var output map[string]*objects.Value
	status := ""
	_ = g.Launch(Config{Input: map[string]*objects.Value{"value": objects.NewValue("expected")}}).Range(func(event Event) {
		if event.Name == EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || !objects.ValueTo[bool](output["result"]) {
		t.Fatalf("unexpected invoke result: status=%q output=%#v", status, output)
	}
}

func TestSpiritInvokeRunsFuncNode(t *testing.T) {
	g, err := (&Builder{}).
		AddFuncActor("double", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue(objects.ValueTo[int](input["value"]) * 2)}, nil
		}, nil).
		AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return GetSpirit(ctx).Invoke(ctx, "double", input)
		}, nil).
		SetEntry("caller", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var output map[string]*objects.Value
	status := ""
	_ = g.Launch(Config{Input: map[string]*objects.Value{"value": objects.NewValue(3)}}).Range(func(event Event) {
		if event.Name == EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || objects.ValueTo[int](output["result"]) != 6 {
		t.Fatalf("unexpected invoke result: status=%q output=%#v", status, output)
	}
}

func TestSpiritInvokeRunsDockIsland(t *testing.T) {
	component := (&Component{}).
		AddFuncActor("dock", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("entry")}, nil
		}, &NodeOptions{Dock: true, Next: []string{"final"}}).
		AddFuncActor("final", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("final")}, nil
		}, nil).
		SetRoot("dock")

	g, err := (&Builder{}).
		AddFuncRouter("source", (func(_ string, _ map[string][]Route) RouterFunc {
			return func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return []Route{{Target: "caller"}}, nil
			}
		})("", nil), &NodeOptions{Next: []string{"component", "caller"}}).
		AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return GetSpirit(ctx).Invoke(ctx, "component", input)
		}, nil).
		AddComponent("component", func() (*Component, error) { return component, nil }).
		SetEntry("source", nil).
		SetExit("caller", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var output map[string]*objects.Value
	status := ""
	_ = g.Launch(Config{}).Range(func(event Event) {
		if event.Name == EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || objects.ValueTo[string](output["value"]) != "final" {
		t.Fatalf("unexpected dock invoke result: status=%q output=%#v", status, output)
	}
}

func TestSpiritInvokeRejectsSystemNodes(t *testing.T) {
	for _, target := range []string{START, END} {
		t.Run(target, func(t *testing.T) {
			g, err := (&Builder{}).
				AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
					_, err := GetSpirit(ctx).Invoke(ctx, objects.ValueTo[string](input["target"]), nil)
					return nil, err
				}, nil).
				AddFuncActor("sink", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
					return nil, nil
				}, nil).
				SetEntry("caller", nil).
				SetExit("caller", nil).
				Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			found := false
			status := ""
			_ = g.Launch(Config{Input: map[string]*objects.Value{"target": objects.NewValue(target)}}).Range(func(event Event) {
				if event.Name == NodeErrEvent {
					for _, value := range event.Data {
						failure := objects.ValueTo[map[string]*objects.Value](value)
						found = found || strings.Contains(objects.ValueTo[string](failure["message"]), "node is not invokable")
					}
				}
				if event.Name == EofEvent {
					status = objects.ValueTo[string](event.Data["status"])
				}
			})
			if status != RuntimeStatusNodeFailed || !found {
				t.Fatalf("unexpected invoke rejection: target=%q status=%q found=%v", target, status, found)
			}
		})
	}
}

func TestSpiritInvokeRejectsNonDockRouterAndResource(t *testing.T) {
	tests := []struct {
		name string
		add  func(*Builder) *Builder
	}{
		{name: "router", add: func(builder *Builder) *Builder {
			return builder.AddFuncRouter("target", func(context.Context, map[string]*objects.Value) ([]Route, error) {
				return nil, nil
			}, nil)
		}},
		{name: "resource", add: func(builder *Builder) *Builder {
			return builder.AddFuncResource("target", func(context.Context, map[string]*objects.Value) (any, string, error) {
				return "resource", "resourceKey", nil
			}, nil)
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			builder := (&Builder{}).AddFuncActor("caller", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
				_, err := GetSpirit(ctx).Invoke(ctx, "target", input)
				return nil, err
			}, nil)
			g, err := test.add(builder).
				SetEntry("caller", nil).
				SetExit("caller", nil).
				Build()
			if err != nil {
				t.Fatalf("build graph: %v", err)
			}
			found := false
			status := ""
			_ = g.Launch(Config{}).Range(func(event Event) {
				if event.Name == NodeErrEvent {
					for _, value := range event.Data {
						failure := objects.ValueTo[map[string]*objects.Value](value)
						found = found || strings.Contains(objects.ValueTo[string](failure["message"]), "node is not invokable")
					}
				}
				if event.Name == EofEvent {
					status = objects.ValueTo[string](event.Data["status"])
				}
			})
			if status != RuntimeStatusNodeFailed || !found {
				t.Fatalf("unexpected invoke rejection: status=%q found=%v", status, found)
			}
		})
	}
}

func TestSpiritInvokeResolvesComponentLocalGraphFirst(t *testing.T) {
	localPredicate, err := (&Builder{}).
		AddFuncActor("value", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("local")}, nil
		}, nil).
		SetEntry("value", nil).
		SetExit("value", nil).
		Build()
	if err != nil {
		t.Fatalf("build local predicate graph: %v", err)
	}
	externalPredicate, err := (&Builder{}).
		AddFuncActor("value", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("external")}, nil
		}, nil).
		SetEntry("value", nil).
		SetExit("value", nil).
		Build()
	if err != nil {
		t.Fatalf("build external predicate graph: %v", err)
	}
	component := (&Component{}).
		AddFuncActor("dock", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			output, err := GetSpirit(ctx).Invoke(ctx, "predicate", input)
			if err != nil {
				return nil, err
			}
			return output, GetSpirit(ctx).SetShared("result", output["result"])
		}, &NodeOptions{Dock: true}).
		AddGraphActor("predicate", func() (*Graph, error) { return localPredicate, nil }, nil).
		SetRoot("dock")

	g, err := (&Builder{}).
		AddGraphActor("predicate", func() (*Graph, error) { return externalPredicate, nil }, nil).
		AddComponent("component", func() (*Component, error) { return component, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"component"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["component"].local != "component@dock" || g.nodes["component@predicate"].local != "component@dock" {
		t.Fatalf("component local scope not set: root=%q predicate=%q", g.nodes["component"].local, g.nodes["component@predicate"].local)
	}
	status := ""
	run := g.Launch(Config{})
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	got := objects.ValueTo[string](run.rt.Shared["result"])
	if status != RuntimeStatusCompleted || got != "local" {
		t.Fatalf("unexpected local invoke result: status=%q result=%q shared=%#v", status, got, run.rt.Shared)
	}
}

func TestSpiritInvokeResolvesNestedComponent(t *testing.T) {
	inner := (&Component{}).
		AddFuncActor("gate", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			output, err := GetSpirit(ctx).Invoke(ctx, "leaf", nil)
			if err != nil {
				return nil, err
			}
			return nil, GetSpirit(ctx).SetShared("result", output["result"])
		}, &NodeOptions{Dock: true, Next: []string{"leaf"}}).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("nested")}, nil
		}, nil).
		SetRoot("gate")
	outer := (&Component{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &NodeOptions{Dock: true, Next: []string{"inner", "leaf"}}).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("outer")}, nil
		}, nil).
		AddComponent("inner", func() (*Component, error) { return inner, nil }).
		SetRoot("gate")

	g, err := (&Builder{}).
		AddComponent("box", func() (*Component, error) { return outer, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"box"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["box"].local != "box@gate" || g.nodes["box@leaf"].local != "box@gate" || g.nodes["box@inner"].local != "box@inner@gate" || g.nodes["box@inner@leaf"].local != "box@inner@gate" {
		t.Fatalf("nested local scope: box=%q leaf=%q inner=%q innerLeaf=%q", g.nodes["box"].local, g.nodes["box@leaf"].local, g.nodes["box@inner"].local, g.nodes["box@inner@leaf"].local)
	}
	status := ""
	run := g.Launch(Config{})
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	got := objects.ValueTo[string](run.rt.Shared["result"])
	if status != RuntimeStatusCompleted || got != "nested" {
		t.Fatalf("unexpected nested invoke result: status=%q result=%q shared=%#v", status, got, run.rt.Shared)
	}
}

func TestSpiritInvokeResolvesComponentRoot(t *testing.T) {
	inner := (&Component{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &NodeOptions{Dock: true, Next: []string{"side"}}).
		AddFuncActor("side", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			leaf, err := GetSpirit(ctx).Invoke(ctx, "leaf", nil)
			if err != nil {
				return nil, err
			}
			return nil, GetSpirit(ctx).SetShared("result", leaf["result"])
		}, nil).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("nested")}, nil
		}, nil).
		SetRoot("gate")
	outer := (&Component{}).
		AddComponent("inner", func() (*Component, error) { return inner, nil }).
		SetRoot("inner")
	g, err := (&Builder{}).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("wrong")}, nil
		}, nil).
		AddComponent("box", func() (*Component, error) { return outer, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"box", "leaf"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["box"].local != "box@inner@gate" || g.nodes["box@inner@leaf"].local != "box@inner@gate" || g.nodes["box@inner@side"].local != "box@inner@gate" {
		t.Fatalf("component root local scope: box=%q leaf=%q side=%q", g.nodes["box"].local, g.nodes["box@inner@leaf"].local, g.nodes["box@inner@side"].local)
	}
	status := ""
	run := g.Launch(Config{})
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	got := objects.ValueTo[string](run.rt.Shared["result"])
	if status != RuntimeStatusCompleted || got != "nested" {
		t.Fatalf("unexpected component root invoke result: status=%q result=%q shared=%#v", status, got, run.rt.Shared)
	}
}

func TestSpiritInvokeResolvesCollapsedComponentInsideAnother(t *testing.T) {
	inner := (&Component{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &NodeOptions{Dock: true, Next: []string{"side"}}).
		AddFuncActor("side", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			leaf, err := GetSpirit(ctx).Invoke(ctx, "leaf", nil)
			if err != nil {
				return nil, err
			}
			return nil, GetSpirit(ctx).SetShared("result", leaf["result"])
		}, nil).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("nested")}, nil
		}, nil).
		SetRoot("gate")
	mid := (&Component{}).
		AddComponent("inner", func() (*Component, error) { return inner, nil }).
		SetRoot("inner")
	outer := (&Component{}).
		AddFuncActor("gate", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &NodeOptions{Dock: true, Next: []string{"mid"}}).
		AddComponent("mid", func() (*Component, error) { return mid, nil }).
		SetRoot("gate")
	g, err := (&Builder{}).
		AddFuncActor("leaf", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("wrong")}, nil
		}, nil).
		AddComponent("box", func() (*Component, error) { return outer, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"box", "leaf"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	if g.nodes["box"].local != "box@gate" || g.nodes["box@mid"].local != "box@mid@inner@gate" || g.nodes["box@mid@inner@leaf"].local != "box@mid@inner@gate" {
		t.Fatalf("collapsed scope: box=%q mid=%q leaf=%q", g.nodes["box"].local, g.nodes["box@mid"].local, g.nodes["box@mid@inner@leaf"].local)
	}
	status := ""
	run := g.Launch(Config{})
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	got := objects.ValueTo[string](run.rt.Shared["result"])
	if status != RuntimeStatusCompleted || got != "nested" {
		t.Fatalf("unexpected collapsed invoke result: status=%q result=%q shared=%#v", status, got, run.rt.Shared)
	}
}

func TestSpiritInvokeAllowsComponentExternalGraphName(t *testing.T) {
	externalPredicate, err := (&Builder{}).
		AddFuncActor("value", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue("external")}, nil
		}, nil).
		SetEntry("value", nil).
		SetExit("value", nil).
		Build()
	if err != nil {
		t.Fatalf("build external predicate graph: %v", err)
	}
	component := (&Component{}).
		AddFuncActor("dock", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			name := objects.ValueTo[string](input["predicate"])
			output, err := GetSpirit(ctx).Invoke(ctx, name, input)
			if err != nil {
				return nil, err
			}
			return output, GetSpirit(ctx).SetShared("result", output["result"])
		}, &NodeOptions{Dock: true}).
		SetRoot("dock")

	g, err := (&Builder{}).
		AddGraphActor("externalPredicate", func() (*Graph, error) { return externalPredicate, nil }, nil).
		AddComponent("component", func() (*Component, error) { return component, nil }).
		AddActor("_entry", nil, &NodeOptions{Next: []string{"component"}}).
		SetEntry("_entry", nil).
		SetExit("_entry", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	status := ""
	run := g.Launch(Config{Input: map[string]*objects.Value{"predicate": objects.NewValue("externalPredicate")}})
	_ = run.Range(func(event Event) {
		if event.Name == EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != RuntimeStatusCompleted || objects.ValueTo[string](run.rt.Shared["result"]) != "external" {
		t.Fatalf("unexpected external invoke result: status=%q shared=%#v", status, run.rt.Shared)
	}
}

func TestReturnedRouterErrorFailsWithoutRouting(t *testing.T) {
	var downstream atomic.Bool
	g, err := (&Builder{}).
		AddFuncRouter("route", func(context.Context, map[string]*objects.Value) ([]Route, error) {
			return []Route{{Target: "next"}}, errors.New("router returned error")
		}, &NodeOptions{Next: []string{"next"}}).
		AddFuncActor("next", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			downstream.Store(true)
			return nil, nil
		}, nil).
		SetEntry("route", nil).
		SetExit("next", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	run := g.Launch(Config{})
	if status := runStatus(run); status != RuntimeStatusNodeFailed || downstream.Load() {
		t.Fatalf("unexpected router error result: status=%q downstream=%v", status, downstream.Load())
	}
}
