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

func TestDecodeJSONIgnoresUnknownFields(t *testing.T) {
	spec, err := ir.DecodeJSON([]byte(`{
		"entry":"work",
		"exit":"work",
		"contract":{},
		"nodes":[{"name":"work","actor":{"id":"Pass","note":"old"}}],
		"edges":[]
	}`))
	if err != nil {
		t.Fatalf("unknown field rejected: %v", err)
	}
	if spec.Entry != "work" || spec.Nodes[0].Actor.Id != "Pass" {
		t.Fatalf("unexpected decoded spec: %#v", spec)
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
			{Name: "component", Component: &ir.ComponentSpec{}, Options: &ir.NodeOptionsSpec{Next: []string{"done"}}},
			{Name: "done", Actor: &ir.ActorSpec{Id: "Pass"}},
		},
	}
	if err := ir.Validate(spec); err == nil || !strings.Contains(err.Error(), "component does not accept node options") {
		t.Fatalf("component options accepted: %v", err)
	}
}

func TestValidateRejectsInlineComponentShape(t *testing.T) {
	dock := ir.NodeSpec{Name: "gate", Actor: &ir.ActorSpec{Id: "Pass"}, Options: &ir.NodeOptionsSpec{Dock: true}}
	cases := []struct {
		name string
		node ir.NodeSpec
		want string
	}{
		{
			name: "root",
			node: ir.NodeSpec{Name: "box", Component: &ir.ComponentSpec{Root: "missing", Nodes: []ir.NodeSpec{dock}}},
			want: "component root not found",
		},
		{
			name: "dock",
			node: ir.NodeSpec{Name: "box", Component: &ir.ComponentSpec{
				Root:  "gate",
				Nodes: []ir.NodeSpec{{Name: "gate", Actor: &ir.ActorSpec{Id: "Pass"}}},
			}},
			want: "component root must be dock",
		},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			spec := ir.Spec{
				Entry: "entry",
				Exit:  "entry",
				Nodes: []ir.NodeSpec{
					{Name: "entry", Actor: &ir.ActorSpec{Id: "Pass"}},
					tt.node,
				},
			}
			err := ir.Validate(spec)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("inline component shape: %v", err)
			}
		})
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

func TestDecodeJSONAcceptsNodeMaxDuration(t *testing.T) {
	spec, err := ir.DecodeJSON([]byte(`{
		"entry":"work",
		"exit":"work",
		"nodes":[{"name":"work","actor":{"id":"Pass"},"options":{"policy":{"maxDuration":"30m"}}}]
	}`))
	if err != nil {
		t.Fatalf("decode maxDuration: %v", err)
	}
	if spec.Nodes[0].Options == nil || spec.Nodes[0].Options.Policy == nil || spec.Nodes[0].Options.Policy.MaxDuration != "30m" {
		t.Fatalf("maxDuration dropped: %#v", spec.Nodes[0].Options)
	}
	spec, err = ir.DecodeJSON([]byte(`{
		"entry":"work",
		"exit":"work",
		"nodes":[{"name":"work","actor":{"id":"Pass"},"options":{"policy":{"maxDuration":"0s"}}}]
	}`))
	if err != nil {
		t.Fatalf("zero maxDuration rejected: %v", err)
	}
	if spec.Nodes[0].Options.Policy.MaxDuration != "0s" {
		t.Fatalf("zero maxDuration dropped: %#v", spec.Nodes[0].Options.Policy)
	}
	for _, value := range []string{"-1s", "later"} {
		_, err := ir.DecodeJSON([]byte(`{
			"entry":"work",
			"exit":"work",
			"nodes":[{"name":"work","actor":{"id":"Pass"},"options":{"policy":{"maxDuration":"` + value + `"}}}]
		}`))
		if err == nil || !strings.Contains(err.Error(), "invalid maxDuration") {
			t.Fatalf("maxDuration %s accepted: %v", value, err)
		}
	}
}
