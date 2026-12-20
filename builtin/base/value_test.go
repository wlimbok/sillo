package base

import (
	"reflect"
	"testing"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestPass(t *testing.T) {
	input := map[string]*objects.Value{"value": objects.NewValue("kept")}
	output := performNode(t, Pass{}, input)
	delete(output, "value")
	if got := objects.ValueTo[string](input["value"]); got != "kept" {
		t.Fatalf("pass output mutated input: %q", got)
	}
}

func TestInputPick(t *testing.T) {
	input := map[string]*objects.Value{
		"messages":   objects.NewValue([]string{"a"}),
		"frameState": objects.NewValue("state"),
		"value":      objects.NewValue("dropped"),
	}
	output := performNode(t, InputPick{Keys: []string{"messages", "missing", "frameState"}}, input)
	if len(output) != 2 || output["messages"] != input["messages"] || output["frameState"] != input["frameState"] || output["value"] != nil {
		t.Fatalf("unexpected picked input: %#v", output)
	}
}

func TestUUID(t *testing.T) {
	first := performNode(t, UUID{}, nil)
	second := performNode(t, UUID{}, nil)
	firstValue := objects.ValueTo[string](first["value"])
	secondValue := objects.ValueTo[string](second["value"])
	if _, err := uuid.Parse(firstValue); err != nil {
		t.Fatalf("invalid UUID: %q", firstValue)
	}
	if firstValue == secondValue {
		t.Fatalf("UUID values should differ: %q", firstValue)
	}
}

func TestConstAndConvert(t *testing.T) {
	constant := performNode(t, Const{Value: map[string]any{"enabled": true}}, nil)
	if got := objects.ValueTo[map[string]bool](constant["value"]); !got["enabled"] {
		t.Fatalf("unexpected constant: %#v", got)
	}

	cases := []struct {
		name  string
		to    string
		input any
		want  any
	}{
		{name: "number to string", to: "string", input: 12.5, want: "12.5"},
		{name: "bool to string", to: "string", input: true, want: "true"},
		{name: "string to number", to: "number", input: "12.5", want: 12.5},
		{name: "bool to number", to: "number", input: true, want: float64(1)},
		{name: "string to bool", to: "bool", input: "false", want: false},
		{name: "number to bool", to: "bool", input: 2, want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			output := performNode(t, Convert{To: tc.to}, map[string]*objects.Value{"value": objects.NewValue(tc.input)})
			if got := objects.ValueTo[any](output["result"]); got != tc.want {
				t.Fatalf("unexpected conversion: got=%#v want=%#v", got, tc.want)
			}
		})
	}
	fixedCases := []struct {
		name  string
		node  graph.Actor
		input any
		want  any
	}{
		{name: "string from number", node: StringFromNumber{}, input: 12.5, want: "12.5"},
		{name: "string from boolean", node: StringFromBoolean{}, input: true, want: "true"},
		{name: "number from string", node: NumberFromString{}, input: "12.5", want: 12.5},
		{name: "number from boolean", node: NumberFromBoolean{}, input: true, want: float64(1)},
		{name: "boolean from string", node: BooleanFromString{}, input: "false", want: false},
		{name: "boolean from number", node: BooleanFromNumber{}, input: 2, want: true},
	}
	for _, tc := range fixedCases {
		t.Run(tc.name, func(t *testing.T) {
			output := performNode(t, tc.node, map[string]*objects.Value{"value": objects.NewValue(tc.input)})
			if got := objects.ValueTo[any](output["result"]); got != tc.want {
				t.Fatalf("unexpected conversion: got=%#v want=%#v", got, tc.want)
			}
		})
	}
	requireNodeError(t, Convert{To: "number"}, map[string]*objects.Value{"value": objects.NewValue("x")}, "convert input")
	requireNodeError(t, Convert{To: "number"}, map[string]*objects.Value{"value": objects.NewValue("NaN")}, "not finite")
	requireNodeError(t, Convert{To: "bool"}, map[string]*objects.Value{"value": objects.NewValue(nil)}, "string, number, or boolean")
}

func TestValueOr(t *testing.T) {
	output := performNode(t, ValueOr{}, map[string]*objects.Value{
		"v0": objects.NewValue(nil),
		"v1": objects.NewValue("first"),
		"v2": objects.NewValue("second"),
	})
	if got := objects.ValueTo[string](output["result"]); got != "first" {
		t.Fatalf("unexpected value or result: %#v", got)
	}

	for _, value := range []any{false, 0, "", []any{}, map[string]any{}} {
		output := performNode(t, ValueOr{}, map[string]*objects.Value{
			"v0": objects.NewValue(value),
			"v1": objects.NewValue("fallback"),
		})
		if got := objects.ValueTo[any](output["result"]); got == "fallback" {
			t.Fatalf("value %#v should not use fallback", value)
		}
	}

	empty := performNode(t, ValueOr{}, map[string]*objects.Value{
		"v0": nil,
		"v1": objects.NewValue(nil),
	})
	if got := objects.ValueTo[any](empty["result"]); got != nil {
		t.Fatalf("expected null result: %#v", got)
	}
}

func TestValueSwitch(t *testing.T) {
	output := performNode(t, ValueSwitch{}, map[string]*objects.Value{
		"condition": objects.NewValue("toolCall"),
		"toolCall":  objects.NewValue(map[string]any{"kind": "call"}),
		"_":         objects.NewValue("default"),
	})
	if got := objects.ValueTo[map[string]string](output["result"]); got["kind"] != "call" {
		t.Fatalf("unexpected switch result: %#v", got)
	}
	if got := objects.ValueTo[string](output["matched"]); got != "toolCall" {
		t.Fatalf("unexpected matched key: %q", got)
	}
	if !objects.ValueTo[bool](output["found"]) {
		t.Fatalf("expected switch to find matching case")
	}

	fallback := performNode(t, ValueSwitch{}, map[string]*objects.Value{
		"condition": objects.NewValue("missing"),
		"_":         objects.NewValue("default"),
	})
	if got := objects.ValueTo[string](fallback["result"]); got != "default" {
		t.Fatalf("unexpected default result: %q", got)
	}
	if got := objects.ValueTo[string](fallback["matched"]); got != "" {
		t.Fatalf("default should report empty matched key: %q", got)
	}
	if objects.ValueTo[bool](fallback["found"]) {
		t.Fatalf("default should report found=false")
	}

	nullFallback := performNode(t, ValueSwitch{}, map[string]*objects.Value{
		"condition": objects.NewValue(nil),
		"_":         objects.NewValue("default"),
	})
	if got := objects.ValueTo[string](nullFallback["result"]); got != "default" {
		t.Fatalf("null condition should use default: %q", got)
	}

	large := performNode(t, ValueSwitch{}, map[string]*objects.Value{
		"condition": objects.NewValue(float64(1234567)),
		"1234567":   objects.NewValue("plain"),
		"_":         objects.NewValue("default"),
	})
	if got := objects.ValueTo[string](large["result"]); got != "plain" {
		t.Fatalf("large number case: %q", got)
	}
	if got := objects.ValueTo[string](large["matched"]); got != "1234567" {
		t.Fatalf("large number matched key: %q", got)
	}

	requireNodeError(t, ValueSwitch{}, map[string]*objects.Value{"condition": objects.NewValue([]any{"x"}), "_": objects.NewValue("default")}, "condition")
	requireNodeError(t, ValueSwitch{}, map[string]*objects.Value{"condition": objects.NewValue("missing")}, "default is missing")
}

func TestValueGetPath(t *testing.T) {
	output := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"role": "assistant", "meta": map[string]any{"items": []any{"a", "b"}}}),
		"path":  objects.NewValue("meta.items[1]"),
	})
	if got := objects.ValueTo[string](output["result"]); got != "b" {
		t.Fatalf("unexpected path value: %#v", got)
	}

	missing := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"role": "assistant"}),
		"path":  objects.NewValue("missing"),
	})
	if got := objects.ValueTo[any](missing["result"]); got != nil {
		t.Fatalf("missing path should return null: %#v", got)
	}

	negative := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue([]any{"a", "b"}),
		"path":  objects.NewValue("[-1]"),
	})
	if got := objects.ValueTo[any](negative["result"]); got != nil {
		t.Fatalf("negative index should return null: %#v", got)
	}

	rooted := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"a": "yes"}),
		"path":  objects.NewValue("$.a"),
	})
	if got := objects.ValueTo[string](rooted["result"]); got != "yes" {
		t.Fatalf("rooted path: %#v", got)
	}
	requireNodeError(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"a": 1}),
		"path":  objects.NewValue("$..a"),
	}, "invalid path")
	requireNodeError(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"a": 1}),
		"path":  objects.NewValue("$."),
	}, "invalid path")

	type hidden struct {
		Hidden string `json:"-"`
	}
	input := hidden{Hidden: "secret"}
	lower := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(input),
		"path":  objects.NewValue("hidden"),
	})
	if got := objects.ValueTo[any](lower["result"]); got != nil {
		t.Fatalf("lower-camel hidden field: %#v", got)
	}
	exact := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(input),
		"path":  objects.NewValue("Hidden"),
	})
	if got := objects.ValueTo[any](exact["result"]); got != nil {
		t.Fatalf("exact hidden field name: %#v", got)
	}
	requireNodeError(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue("hello"),
		"path":  objects.NewValue("a"),
	}, "not an object")
}

func TestValueMatchesWhere(t *testing.T) {
	output := performNode(t, ValueMatchesWhere{}, map[string]*objects.Value{
		"value": objects.NewValue(map[string]any{"role": "assistant", "status": 2, "meta": map[string]any{"items": []any{"a", "b"}}}),
		"where": objects.NewValue(map[string]any{"role": "assistant", "meta.items[1]": "b"}),
	})
	if !objects.ValueTo[bool](output["result"]) {
		t.Fatalf("expected value to match where")
	}

	primitive := performNode(t, ValueMatchesWhere{}, map[string]*objects.Value{
		"value": objects.NewValue("assistant"),
		"where": objects.NewValue(map[string]any{"$": "assistant"}),
	})
	if !objects.ValueTo[bool](primitive["result"]) {
		t.Fatalf("expected primitive to match where")
	}
	requireNodeError(t, ValueMatchesWhere{}, map[string]*objects.Value{
		"value": objects.NewValue("hello"),
		"where": objects.NewValue(map[string]any{"a": "hello"}),
	}, "not an object")
	name := "limbo"
	flag := true
	matched := performNode(t, ValueMatchesWhere{}, map[string]*objects.Value{
		"value": objects.NewValue(struct {
			Name *string
			Flag *bool
		}{Name: &name, Flag: &flag}),
		"where": objects.NewValue(map[string]any{"Name": "limbo", "Flag": true}),
	})
	if !objects.ValueTo[bool](matched["result"]) {
		t.Fatal("pointer fields did not match where")
	}
}

func TestTypeOf(t *testing.T) {
	cases := []struct {
		value any
		want  string
	}{
		{value: nil, want: "null"},
		{value: true, want: "boolean"},
		{value: 1, want: "number"},
		{value: "value", want: "string"},
		{value: []any{}, want: "array"},
		{value: map[string]any{}, want: "object"},
	}
	for _, test := range cases {
		output := performNode(t, TypeOf{}, map[string]*objects.Value{"value": objects.NewValue(test.value)})
		if got := objects.ValueTo[string](output["result"]); got != test.want {
			t.Fatalf("value %#v: got=%q want=%q", test.value, got, test.want)
		}
	}
	output := performNode(t, TypeOf{}, nil)
	if got := objects.ValueTo[string](output["result"]); got != "null" {
		t.Fatalf("omitted value: got=%q want=null", got)
	}
}

func TestRequireNodes(t *testing.T) {
	cases := []struct {
		name  string
		node  graph.Actor
		input any
		want  any
	}{
		{name: "string", node: RequireString{}, input: "value", want: "value"},
		{name: "number", node: RequireNumber{}, input: 12, want: float64(12)},
		{name: "boolean", node: RequireBoolean{}, input: true, want: true},
		{name: "object", node: RequireObject{}, input: map[string]any{"name": "limbo"}, want: map[string]any{"name": "limbo"}},
		{name: "array", node: RequireArray{}, input: []any{"a", 2}, want: []any{"a", 2}},
		{name: "string array", node: RequireStringArray{}, input: []any{"a", "b"}, want: []any{"a", "b"}},
		{name: "number array", node: RequireNumberArray{}, input: []any{1, 2.5}, want: []any{1, 2.5}},
		{name: "boolean array", node: RequireBooleanArray{}, input: []any{true, false}, want: []any{true, false}},
		{name: "object array", node: RequireObjectArray{}, input: []any{map[string]any{"name": "limbo"}}, want: []any{map[string]any{"name": "limbo"}}},
		{name: "null array", node: RequireNullArray{}, input: []any{nil, nil}, want: []any{nil, nil}},
		{name: "null", node: RequireNull{}, input: nil, want: nil},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			output := performNode(t, test.node, map[string]*objects.Value{"value": objects.NewValue(test.input)})
			if got := objects.ValueTo[any](output["result"]); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("unexpected require result: got=%#v want=%#v", got, test.want)
			}
		})
	}

	rejects := []struct {
		name  string
		node  graph.Actor
		input any
	}{
		{name: "string", node: RequireString{}, input: 1},
		{name: "number", node: RequireNumber{}, input: "1"},
		{name: "boolean", node: RequireBoolean{}, input: 1},
		{name: "object", node: RequireObject{}, input: []any{}},
		{name: "array", node: RequireArray{}, input: map[string]any{}},
		{name: "string array", node: RequireStringArray{}, input: []any{"a", 1}},
		{name: "number array", node: RequireNumberArray{}, input: []any{1, "2"}},
		{name: "boolean array", node: RequireBooleanArray{}, input: []any{true, 1}},
		{name: "object array", node: RequireObjectArray{}, input: []any{map[string]any{}, []any{}}},
		{name: "null array", node: RequireNullArray{}, input: []any{nil, ""}},
		{name: "null", node: RequireNull{}, input: ""},
	}
	for _, test := range rejects {
		t.Run("reject "+test.name, func(t *testing.T) {
			requireNodeError(t, test.node, map[string]*objects.Value{"value": objects.NewValue(test.input)}, "must be of type")
		})
	}
}

func TestJSONNodes(t *testing.T) {
	parsed := performNode(t, ParseJSON{}, map[string]*objects.Value{"value": objects.NewValue(`{"name":"limbo","items":[1,true]}`)})
	value := objects.ValueTo[map[string]any](parsed["result"])
	if value["name"] != "limbo" {
		t.Fatalf("unexpected parsed value: %#v", value)
	}
	encoded := performNode(t, StringifyJSON{}, map[string]*objects.Value{"value": parsed["result"]})
	if got := objects.ValueTo[string](encoded["result"]); got != `{"items":[1,true],"name":"limbo"}` {
		t.Fatalf("unexpected encoded value: %s", got)
	}
	requireNodeError(t, ParseJSON{}, map[string]*objects.Value{"value": objects.NewValue("{")}, "parse input")
	encodedNil := performNode(t, StringifyJSON{}, nil)
	if got := objects.ValueTo[string](encodedNil["result"]); got != "null" {
		t.Fatalf("omitted value: got=%q want=null", got)
	}
}
