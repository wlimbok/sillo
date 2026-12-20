package ir_test

import (
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ir"
)

func TestDecodeJSONUsesCurrentNodeShape(t *testing.T) {
	spec, err := ir.DecodeJSON([]byte(`{
		"version":"v1",
		"entry":"source",
		"exit":"target",
		"contract":{
			"inputs":{"value":{"type":"string","required":true}},
			"outputs":{"message":{"type":"string","required":true}}
		},
		"nodes":[
			{
				"name":"source",
				"actor":{"id":"Pass"},
				"options":{
					"next":["target"],
					"keymaps":{"target":{"value":"message"}}
				}
			},
			{"name":"target","actor":{"id":"Pass"}}
		]
	}`))
	if err != nil {
		t.Fatalf("decode current IR: %v", err)
	}
	if spec.Entry != "source" || spec.Exit != "target" || spec.Nodes[0].Actor.Id != "Pass" {
		t.Fatalf("unexpected decoded spec: %#v", spec)
	}
	if got := spec.Nodes[0].Options.Keymaps["target"]["value"]; got != "message" {
		t.Fatalf("unexpected keymap target: %q", got)
	}
}

func TestDecodeJSONRejectsLegacyFields(t *testing.T) {
	_, err := ir.DecodeJSON([]byte(`{
		"entry":"work",
		"exit":"work",
		"contract":{},
		"nodes":[{"name":"work","actor":{"id":"Pass"}}],
		"edges":[]
	}`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("legacy field accepted: %v", err)
	}
}

func TestValidateRequiresExactlyOneNodeShape(t *testing.T) {
	spec := ir.Spec{
		Entry: "work",
		Exit:  "work",
		Nodes: []ir.NodeSpec{{
			Name:   "work",
			Actor:  &ir.ActorSpec{Id: "Pass"},
			Router: &ir.RouterSpec{Id: "PassRouter"},
		}},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("ambiguous node accepted: %v", err)
	}
}

func TestValidateRejectsArrayWithoutElement(t *testing.T) {
	spec := ir.Spec{
		Entry: "work",
		Exit:  "work",
		Contract: ir.ContractDefinition{Inputs: map[string]ir.FieldDefinition{
			"values": {TypeDefinition: ir.TypeDefinition{Type: ir.TypeArray}},
		}},
		Nodes: []ir.NodeSpec{{Name: "work", Actor: &ir.ActorSpec{Id: "Pass"}}},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "array element") {
		t.Fatalf("untyped array accepted: %v", err)
	}
}

func TestValidateRejectsComponentOptions(t *testing.T) {
	spec := ir.Spec{
		Entry: "component",
		Exit:  "done",
		Nodes: []ir.NodeSpec{
			{Name: "component", Component: &ir.ComponentSpec{Id: "worker"}, Options: &ir.NodeOptionsSpec{Next: []string{"done"}}},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "component does not accept node options") {
		t.Fatalf("component options accepted: %v", err)
	}
}

func TestValidateRejectsUnreachableExit(t *testing.T) {
	spec := ir.Spec{
		Entry: "entry",
		Exit:  "exit",
		Nodes: []ir.NodeSpec{
			{Name: "entry", Actor: &ir.ActorSpec{Id: "Pass"}},
			{Name: "exit", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("unreachable exit accepted: %v", err)
	}
}
func TestValidateRejectsDockExit(t *testing.T) {
	spec := ir.Spec{
		Entry: "dock",
		Exit:  "dock",
		Nodes: []ir.NodeSpec{{
			Name:    "dock",
			Actor:   &ir.ActorSpec{Id: "Pass"},
			Options: &ir.NodeOptionsSpec{Dock: true},
		}},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "dock cannot be graph exit") {
		t.Fatalf("dock exit accepted: %v", err)
	}
}

func TestValidateAllowsPromiseRebinding(t *testing.T) {
	spec := ir.Spec{
		Entry: "route",
		Exit:  "latest",
		Nodes: []ir.NodeSpec{
			{
				Name: "route",
				Router: &ir.RouterSpec{Id: "PassRouter", Branches: map[string][]ir.RouteSpec{
					"_": {
						{Target: "old", As: "result"},
						{Target: "latest", As: "result"},
					},
				}},
				Options: &ir.NodeOptionsSpec{Next: []string{"old", "latest"}},
			},
			{Name: "old", Actor: &ir.ActorSpec{Id: "Pass"}},
			{Name: "latest", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	}
	if err := ir.Validate(spec); err != nil {
		t.Fatalf("promise rebinding rejected: %v", err)
	}
}
