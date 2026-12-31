package ir_test

import (
	"context"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/ir"
	"github.com/wlimbok/sillo/objects"
)

type actorFunc func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error)

func (fn actorFunc) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return fn(ctx, input)
}

type routerFunc func(context.Context, map[string]*objects.Value) ([]graph.Route, error)

func (fn routerFunc) Select(ctx context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	return fn(ctx, input)
}

func requiredField(typ string) ir.FieldDefinition {
	return ir.FieldDefinition{TypeDefinition: ir.TypeDefinition{Type: typ}, Required: true}
}

func TestCompilerBuildsTypedActorFlow(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{
		Id: "source",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": objects.NewValue("ok")}, nil
		}), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"message": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"result": requiredField(ir.TypeString)},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": input["message"]}, nil
		}), nil
	})

	compiled, err := compiler.Compile(ir.Spec{
		Id:    "typed-flow",
		Entry: "source",
		Exit:  "target",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"result": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name:  "source",
				Actor: &ir.ActorSpec{Id: "source"},
				Options: &ir.NodeOptionsSpec{
					Next:    []string{"target"},
					Keymaps: map[string]map[string]string{"target": {"value": "message"}},
				},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	})
	if err != nil {
		t.Fatalf("compile typed actor flow: %v", err)
	}

	var status, result string
	if err := compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			result = objects.ValueTo[string](output["result"])
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run typed actor flow: %v", err)
	}
	if status != graph.RuntimeStatusCompleted || result != "ok" {
		t.Fatalf("unexpected run result: status=%q result=%q", status, result)
	}
}

func TestCompilerBuildsTerminalKeymaps(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{
		Id: "entry",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"value": requiredField(ir.TypeString),
			},
			Outputs: map[string]ir.FieldDefinition{
				"internal": requiredField(ir.TypeString),
			},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"internal": input["value"]}, nil
		}), nil
	})

	compiled, err := compiler.Compile(ir.Spec{
		Entry:       "entry",
		EntryKeymap: map[string]string{"external": "value"},
		Exit:        "entry",
		ExitKeymap:  map[string]string{"internal": "public"},
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"external": requiredField(ir.TypeString),
			},
			Outputs: map[string]ir.FieldDefinition{
				"public": requiredField(ir.TypeString),
			},
		},
		Nodes: []ir.NodeSpec{{Name: "entry", Actor: &ir.ActorSpec{Id: "entry"}}},
	})
	if err != nil {
		t.Fatalf("compile terminal keymap flow: %v", err)
	}

	var status, result string
	if err := compiled.Launch(graph.Config{Input: map[string]*objects.Value{"external": objects.NewValue("ok")}}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			result = objects.ValueTo[string](output["public"])
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run terminal keymap flow: %v", err)
	}
	if status != graph.RuntimeStatusCompleted || result != "ok" {
		t.Fatalf("unexpected terminal keymap result: status=%q result=%q", status, result)
	}
}

func TestCompilerBuildsRouterNode(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"condition": requiredField(ir.TypeBoolean),
		}},
	}}, func(spec ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
			branch := "false"
			if objects.ValueTo[bool](input["condition"]) {
				branch = "true"
			}
			routes := spec.Branches[branch]
			result := make([]graph.Route, len(routes))
			for index, route := range routes {
				result[index] = graph.Route{Target: route.Target}
			}
			return result, nil
		}), nil
	})
	compiler.RegisterActor(ir.Definition{Id: "done"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	compiled, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"condition": requiredField(ir.TypeBoolean),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"true": {{Target: "done"}}, "false": {{Target: "done"}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "done"}},
		},
	})
	if err != nil {
		t.Fatalf("compile router flow: %v", err)
	}
	var status string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{"condition": objects.NewValue(true)}}).Range(func(event graph.Event) {
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("router flow status: %q", status)
	}
}

func TestCompilerBuildsInlineGraph(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{Id: "pass"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return input, nil
		}), nil
	})
	inline := ir.Spec{
		Entry: "inner",
		Exit:  "inner",
		Nodes: []ir.NodeSpec{{Name: "inner", Actor: &ir.ActorSpec{Id: "pass"}}},
	}
	if _, err := compiler.Compile(ir.Spec{
		Entry: "sub",
		Exit:  "sub",
		Nodes: []ir.NodeSpec{{Name: "sub", Graph: &ir.GraphSpec{Inline: &inline}}},
	}); err != nil {
		t.Fatalf("compile inline graph: %v", err)
	}
}

func TestCompilerAppliesTypeArgsInsideInlineGraph(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{
		Id: "pass",
		Contract: ir.ContractDefinition{
			Inputs:  map[string]ir.FieldDefinition{"value": requiredField(ir.TypeString)},
			Outputs: map[string]ir.FieldDefinition{"value": requiredField(ir.TypeString)},
		},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	param := ir.TypeDefinition{Type: "$T"}
	inline := ir.Spec{
		Entry: "inner",
		Exit:  "inner",
		Contract: ir.ContractDefinition{
			TypeParams: []string{"T"},
			Inputs:     map[string]ir.FieldDefinition{"value": {TypeDefinition: param, Required: true}},
			Outputs:    map[string]ir.FieldDefinition{"value": {TypeDefinition: param, Required: true}},
		},
		Nodes: []ir.NodeSpec{{Name: "inner", Actor: &ir.ActorSpec{Id: "pass"}}},
	}
	spec := func(arg ir.TypeDefinition) ir.Spec {
		return ir.Spec{
			Entry: "sub",
			Exit:  "sub",
			Contract: ir.ContractDefinition{
				Inputs:  map[string]ir.FieldDefinition{"value": requiredField(ir.TypeString)},
				Outputs: map[string]ir.FieldDefinition{"value": requiredField(ir.TypeString)},
			},
			Nodes: []ir.NodeSpec{{
				Name:     "sub",
				Graph:    &ir.GraphSpec{Inline: &inline},
				Contract: &ir.ContractDefinition{TypeArgs: map[string]ir.TypeDefinition{"T": arg}},
			}},
		}
	}
	if _, err := compiler.Compile(spec(ir.TypeDefinition{Type: ir.TypeString})); err != nil {
		t.Fatalf("inline graph type argument: %v", err)
	}
	if _, err := compiler.Compile(spec(ir.TypeDefinition{Type: ir.TypeNumber})); err == nil {
		t.Fatal("number type argument was accepted for a string node")
	}
}

func TestCompilerRegistersComponent(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{Id: "entry"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterComponent(ir.Definition{Id: "worker"}, func(ir.ComponentSpec) (graph.ComponentFactory, error) {
		return func() (*graph.Component, error) {
			return (&graph.Component{}).
				AddFuncActor("root", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }, &graph.NodeOptions{Dock: true}).
				SetRoot("root"), nil
		}, nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "entry",
		Exit:  "entry",
		Nodes: []ir.NodeSpec{
			{Name: "entry", Actor: &ir.ActorSpec{Id: "entry"}},
			{Name: "worker", Component: &ir.ComponentSpec{Id: "worker"}},
		},
	}); err != nil {
		t.Fatalf("compile component: %v", err)
	}
}

func TestCompilerInlineComponentRunsInnerNode(t *testing.T) {
	compiler := ir.New()
	ran := false
	compiler.RegisterActor(ir.Definition{Id: "entry"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{Id: "leaf"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			ran = true
			return nil, nil
		}), nil
	})
	compiled, err := compiler.Compile(ir.Spec{
		Entry: "entry",
		Exit:  "entry",
		Nodes: []ir.NodeSpec{
			{Name: "entry", Actor: &ir.ActorSpec{Id: "entry"}, Options: &ir.NodeOptionsSpec{Next: []string{"box"}}},
			{Name: "box", Component: &ir.ComponentSpec{Inline: &ir.IslandSpec{
				Root: "gate",
				Nodes: []ir.NodeSpec{
					{Name: "gate", Actor: &ir.ActorSpec{Id: "entry"}, Options: &ir.NodeOptionsSpec{Dock: true, Next: []string{"leaf"}}},
					{Name: "leaf", Actor: &ir.ActorSpec{Id: "leaf"}},
				},
			}}},
		},
	})
	if err != nil {
		t.Fatalf("compile inline component: %v", err)
	}
	if err := compiled.Launch(graph.Config{}).Range(func(graph.Event) {}); err != nil {
		t.Fatalf("run inline component: %v", err)
	}
	if !ran {
		t.Fatal("inline component inner node did not run")
	}
}

func TestCompilerNestedInlineComponentRunsInnerNode(t *testing.T) {
	compiler := ir.New()
	ran := false
	compiler.RegisterActor(ir.Definition{Id: "entry"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{Id: "leaf"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			ran = true
			return nil, nil
		}), nil
	})
	compiled, err := compiler.Compile(ir.Spec{
		Entry: "entry",
		Exit:  "entry",
		Nodes: []ir.NodeSpec{
			{Name: "entry", Actor: &ir.ActorSpec{Id: "entry"}, Options: &ir.NodeOptionsSpec{Next: []string{"box"}}},
			{Name: "box", Component: &ir.ComponentSpec{Inline: &ir.IslandSpec{
				Root: "gate",
				Nodes: []ir.NodeSpec{
					{Name: "gate", Actor: &ir.ActorSpec{Id: "entry"}, Options: &ir.NodeOptionsSpec{Dock: true, Next: []string{"inner"}}},
					{Name: "inner", Component: &ir.ComponentSpec{Inline: &ir.IslandSpec{
						Root: "gate",
						Nodes: []ir.NodeSpec{
							{Name: "gate", Actor: &ir.ActorSpec{Id: "entry"}, Options: &ir.NodeOptionsSpec{Dock: true, Next: []string{"leaf"}}},
							{Name: "leaf", Actor: &ir.ActorSpec{Id: "leaf"}},
						},
					}}},
				},
			}}},
		},
	})
	if err != nil {
		t.Fatalf("compile nested inline component: %v", err)
	}
	if err := compiled.Launch(graph.Config{}).Range(func(graph.Event) {}); err != nil {
		t.Fatalf("run nested inline component: %v", err)
	}
	if !ran {
		t.Fatal("nested inline component inner node did not run")
	}
}

type testResource struct{}

func (testResource) Load(context.Context, map[string]*objects.Value) (any, string, error) {
	return "resource", "resourceKey", nil
}

func TestCompilerAllowsNullableValueToAnyInput(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{
		Id: "source",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString, Nullable: true}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeAny),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "source",
		Exit:  "target",
		Nodes: []ir.NodeSpec{
			{Name: "source", Actor: &ir.ActorSpec{Id: "source"}, Options: &ir.NodeOptionsSpec{Next: []string{"target"}}},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err != nil {
		t.Fatalf("nullable value to any input rejected: %v", err)
	}
}

func TestCompilerRegistersResource(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterResource(ir.Definition{
		Id: "client",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"resourceKey": requiredField(ir.TypeString),
		}},
	}, func(ir.ResourceSpec) (graph.Resource, error) {
		return testResource{}, nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "client",
		Exit:  "client",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"resourceKey": requiredField(ir.TypeString),
		}},
		Nodes: []ir.NodeSpec{{Name: "client", Resource: &ir.ResourceSpec{Id: "client"}}},
	}); err != nil {
		t.Fatalf("compile resource: %v", err)
	}
}
func TestCompilerAcceptsNullForNullableRouteInput(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString, Nullable: true}, Required: true},
		}},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{{Target: "target", Payload: map[string]*objects.Value{"value": nil}}}, nil
		}), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeString, Nullable: true}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"value": nil}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err != nil {
		t.Fatalf("compile nullable route payload: %v", err)
	}
}

func TestCompilerAcceptsRoutePayloadOutsideRouterContract(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeString),
		}},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"name": requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"name": "root"}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err != nil {
		t.Fatalf("compile route payload outside router contract: %v", err)
	}
}

func TestCompilerRejectsRoutePayloadTypeMismatch(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Outputs: map[string]ir.FieldDefinition{
			"name": requiredField(ir.TypeString),
		}},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"name": requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"name": 1}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err == nil {
		t.Fatal("route payload with incompatible field type was accepted")
	}
}

func TestCompilerChecksExplicitRoutePayloadAgainstOutputContract(t *testing.T) {
	compiler := ir.New()
	element := ir.TypeDefinition{Type: ir.TypeAny}
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{
			Inputs: map[string]ir.FieldDefinition{
				"parts": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &element}, Required: true},
			},
			Outputs: map[string]ir.FieldDefinition{
				"arguments": requiredField(ir.TypeString),
			},
		},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"arguments": requiredField(ir.TypeAny),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"parts": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray, Element: &element}, Required: true},
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"arguments": 1}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err == nil {
		t.Fatal("route payload outside the output contract type was accepted")
	}
}

func TestCompilerKeepsLiteralTypeForPayloadFieldOutsideOutputContract(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeAny}},
		}},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"value": "hi"}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err != nil {
		t.Fatalf("literal route payload was typed as the router input: %v", err)
	}
}

func TestCompilerDoesNotCheckExplicitPayloadAgainstRouterInput(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{
		Id: "route",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeBoolean),
		}},
	}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeString),
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	if _, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "target",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"value": requiredField(ir.TypeBoolean),
		}},
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"_": {{Target: "target", Payload: map[string]any{"value": "yes"}}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"target"}},
			},
			{Name: "target", Actor: &ir.ActorSpec{Id: "target"}},
		},
	}); err != nil {
		t.Fatalf("explicit payload was checked against the router input: %v", err)
	}
}

func TestCatalogReturnsDetachedCopy(t *testing.T) {
	compiler := ir.New()
	inputs := map[string]ir.FieldDefinition{"initial": requiredField(ir.TypeString)}
	compiler.RegisterActor(ir.Definition{
		Id:       "real",
		Contract: ir.ContractDefinition{Inputs: inputs},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) { return nil, nil }), nil
	})
	inputs["afterRegistration"] = requiredField(ir.TypeString)
	catalog := compiler.Catalog()
	catalog.Actors["fake"] = ir.Definition{Id: "fake"}
	definition := catalog.Actors["real"]
	definition.Contract.Inputs = map[string]ir.FieldDefinition{"mutated": requiredField(ir.TypeString)}
	catalog.Actors["real"] = definition
	fresh := compiler.Catalog()
	if _, exists := fresh.Actors["fake"]; exists {
		t.Fatal("catalog insertion mutated compiler")
	}
	if _, exists := fresh.Actors["real"].Contract.Inputs["afterRegistration"]; exists {
		t.Fatal("registered definition retained caller-owned contract map")
	}
	if _, exists := fresh.Actors["real"].Contract.Inputs["mutated"]; exists {
		t.Fatal("catalog contract mutation changed compiler")
	}
}

func TestCompilerRejectsRepeatedOrdinaryRouteTarget(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterActor(ir.Definition{Id: "pass"}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{Id: "route"}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	_, err := compiler.Compile(ir.Spec{
		Entry: "route",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
					"go": {{Target: "done"}, {Target: "done"}},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"done"}},
			},
			{Name: "done", Actor: &ir.ActorSpec{Id: "pass"}},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("repeated ordinary target: %v", err)
	}
}

func TestCompilerAcceptsEmptyArrayPayload(t *testing.T) {
	compiler := ir.New()
	stringArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &ir.TypeDefinition{Type: ir.TypeString}}
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{Id: "route"}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "take",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"items": {TypeDefinition: stringArray, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	spec := func(items any) ir.Spec {
		return ir.Spec{
			Entry: "route",
			Exit:  "take",
			Nodes: []ir.NodeSpec{
				{
					Name: "route",
					Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
						"_": {{Target: "take", Payload: map[string]any{"items": items}}},
					}},
					Options: &ir.NodeOptionsSpec{Next: []string{"take"}},
				},
				{Name: "take", Actor: &ir.ActorSpec{Id: "take"}},
			},
		}
	}
	if _, err := compiler.Compile(spec([]any{})); err != nil {
		t.Fatalf("empty array payload: %v", err)
	}
	if _, err := compiler.Compile(spec([]any{float64(1)})); err == nil {
		t.Fatal("number array payload was accepted as array<string>")
	}
}

func TestCompilerRejectsNullObjectPayload(t *testing.T) {
	compiler := ir.New()
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{Id: "route"}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	compiler.RegisterActor(ir.Definition{
		Id: "take",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"obj": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeObject}, Required: true},
		}},
	}, func(ir.ActorSpec) (graph.Actor, error) {
		return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}), nil
	})
	spec := func(obj any) ir.Spec {
		return ir.Spec{
			Entry: "route",
			Exit:  "take",
			Nodes: []ir.NodeSpec{
				{
					Name: "route",
					Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
						"_": {{Target: "take", Payload: map[string]any{"obj": obj}}},
					}},
					Options: &ir.NodeOptionsSpec{Next: []string{"take"}},
				},
				{Name: "take", Actor: &ir.ActorSpec{Id: "take"}},
			},
		}
	}
	if _, err := compiler.Compile(spec(map[string]any{})); err != nil {
		t.Fatalf("empty map payload: %v", err)
	}
	if _, err := compiler.Compile(spec(nil)); err == nil || !strings.Contains(err.Error(), "null") {
		t.Fatalf("null payload: %v", err)
	}
}

func TestCompilerJoinsNullArrayElementAsNullable(t *testing.T) {
	compiler := ir.New()
	stringOrNull := ir.TypeDefinition{Type: ir.TypeString, Nullable: true}
	nullableArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &stringOrNull}
	plainArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &ir.TypeDefinition{Type: ir.TypeString}}
	compiler.RegisterRouter(ir.RouterDefinition{Definition: ir.Definition{Id: "route"}}, func(ir.RouterSpec) (graph.Router, error) {
		return routerFunc(func(context.Context, map[string]*objects.Value) ([]graph.Route, error) { return nil, nil }), nil
	})
	register := func(id string, items ir.TypeDefinition) {
		compiler.RegisterActor(ir.Definition{
			Id: id,
			Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
				"items": {TypeDefinition: items, Required: true},
			}},
		}, func(ir.ActorSpec) (graph.Actor, error) {
			return actorFunc(func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
				return nil, nil
			}), nil
		})
	}
	register("take", nullableArray)
	register("strict", plainArray)
	spec := func(target string, items any) ir.Spec {
		return ir.Spec{
			Entry: "route",
			Exit:  target,
			Nodes: []ir.NodeSpec{
				{
					Name: "route",
					Router: &ir.RouterSpec{Id: "route", Branches: map[string][]ir.RouteSpec{
						"_": {{Target: target, Payload: map[string]any{"items": items}}},
					}},
					Options: &ir.NodeOptionsSpec{Next: []string{target}},
				},
				{Name: target, Actor: &ir.ActorSpec{Id: target}},
			},
		}
	}
	mixed := []any{"a", nil}
	if _, err := compiler.Compile(spec("take", mixed)); err != nil {
		t.Fatalf("string and null array payload: %v", err)
	}
	if _, err := compiler.Compile(spec("take", []any{nil, nil})); err != nil {
		t.Fatalf("null array payload: %v", err)
	}
	if _, err := compiler.Compile(spec("strict", mixed)); err == nil {
		t.Fatal("string and null array payload was accepted as array<string>")
	}
	if _, err := compiler.Compile(spec("take", []any{"a", 1})); err == nil {
		t.Fatal("string and number array payload was accepted as array<string?>")
	}
	stringType := ir.TypeDefinition{Type: ir.TypeString}
	nullableStringArray := ir.TypeDefinition{Type: ir.TypeArray, Element: &stringType, Nullable: true}
	register("nested", ir.TypeDefinition{Type: ir.TypeArray, Element: &nullableStringArray})
	nested := []any{nil, []any{}, []any{"a"}}
	if _, err := compiler.Compile(spec("nested", nested)); err != nil {
		t.Fatalf("null, empty array, string array: %v", err)
	}
	if _, err := compiler.Compile(spec("nested", []any{[]any{}, []any{"a"}, nil})); err != nil {
		t.Fatalf("reordered null and arrays: %v", err)
	}
	if _, err := compiler.Compile(spec("nested", []any{nil, []any{}, []any{1}})); err == nil {
		t.Fatal("null and number array was accepted as array<array<string>?>")
	}
}

func TestBuiltinMutexConfigKey(t *testing.T) {
	_, err := ir.NewBuiltin().CompileJSON([]byte(`{
	  "version": "v1",
	  "id": "mutex-key",
	  "entry": "lock",
	  "exit": "unlock",
	  "contract": {"inputs": {}, "outputs": {}},
	  "nodes": [
	    {"name": "lock", "actor": {"id": "AcquireMutex", "config": {"key": "k"}}, "options": {"next": ["unlock"]}},
	    {"name": "unlock", "actor": {"id": "ReleaseMutex", "config": {"key": "k"}}}
	  ]
	}`))
	if err != nil {
		t.Fatal(err)
	}
}
