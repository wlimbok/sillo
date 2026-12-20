package base

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestCalculate(t *testing.T) {
	for name, test := range map[string]struct {
		operator string
		left     any
		right    any
		want     float64
	}{
		"negate":  {operator: "neg", left: 3, want: -3},
		"round":   {operator: "round", left: 2.6, want: 3},
		"modulus": {operator: "mod", left: 7, right: 3, want: 1},
		"maximum": {operator: "max", left: 7, right: 3, want: 7},
	} {
		t.Run(name, func(t *testing.T) {
			testInput := map[string]*objects.Value{"left": objects.NewValue(test.left)}
			if test.right != nil {
				testInput["right"] = objects.NewValue(test.right)
			}
			output := performNode(t, Calculate{Operator: test.operator}, testInput)
			if got := objects.ValueTo[float64](output["result"]); got != test.want {
				t.Fatalf("unexpected result: got=%v want=%v", got, test.want)
			}
		})
	}
}

func TestFixedCalculateNodes(t *testing.T) {
	for name, test := range map[string]struct {
		node  graph.Actor
		input map[string]*objects.Value
		want  float64
	}{
		"negate":  {node: Negate{}, input: map[string]*objects.Value{"left": objects.NewValue(3)}, want: -3},
		"add":     {node: Add{}, input: map[string]*objects.Value{"left": objects.NewValue(2), "right": objects.NewValue(3)}, want: 5},
		"maximum": {node: Maximum{}, input: map[string]*objects.Value{"left": objects.NewValue(2), "right": objects.NewValue(3)}, want: 3},
	} {
		t.Run(name, func(t *testing.T) {
			output := performNode(t, test.node, test.input)
			if got := objects.ValueTo[float64](output["result"]); got != test.want {
				t.Fatalf("unexpected result: got=%v want=%v", got, test.want)
			}
		})
	}
}

func TestAddStructDefault(t *testing.T) {
	output := performNode(t, Add{Left: 10}, map[string]*objects.Value{"right": objects.NewValue(4)})
	if got := objects.ValueTo[float64](output["result"]); got != 14 {
		t.Fatalf("default left: got=%v want=14", got)
	}
	output = performNode(t, Add{Left: 10}, map[string]*objects.Value{
		"left": objects.NewValue(2), "right": objects.NewValue(3),
	})
	if got := objects.ValueTo[float64](output["result"]); got != 5 {
		t.Fatalf("input override: got=%v want=5", got)
	}
	output = performNode(t, Add{}, map[string]*objects.Value{"right": objects.NewValue(4)})
	if got := objects.ValueTo[float64](output["result"]); got != 4 {
		t.Fatalf("zero left: got=%v want=4", got)
	}
}
func TestCalculateRejectsInvalidInput(t *testing.T) {
	requireNodeError(t, Calculate{Operator: "div"}, map[string]*objects.Value{
		"left": objects.NewValue(1), "right": objects.NewValue(0),
	}, "division by zero")
	requireNodeError(t, Calculate{Operator: "mod"}, map[string]*objects.Value{
		"left": objects.NewValue(1), "right": objects.NewValue(0),
	}, "modulus by zero")
	output := performNode(t, Calculate{Operator: "add"}, map[string]*objects.Value{
		"left": objects.NewValue("1"), "right": objects.NewValue(2),
	})
	if got := objects.ValueTo[float64](output["result"]); got != 2 {
		t.Fatalf("wrong-type left: got=%v want=2", got)
	}
	_, err := (Calculate{Operator: "pow"}).Perform(context.Background(), map[string]*objects.Value{
		"left": objects.NewValue(-1), "right": objects.NewValue(0.5),
	})
	if err == nil || !strings.Contains(err.Error(), "finite") {
		t.Fatalf("unexpected non-finite error: %v", err)
	}
}

func TestLengthOf(t *testing.T) {
	for name, test := range map[string]struct {
		value any
		want  int
	}{
		"string":       {value: "你a", want: 2},
		"array":        {value: []any{1, 2}, want: 2},
		"typed array":  {value: []int{1, 2}, want: 2},
		"object":       {value: map[string]any{"a": 1}, want: 1},
		"typed object": {value: map[string]int{"a": 1}, want: 1},
		"struct":       {value: struct{ Name string }{Name: "limbo"}, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			output := performNode(t, LengthOf{}, map[string]*objects.Value{"value": objects.NewValue(test.value)})
			if got := objects.ValueTo[int](output["result"]); got != test.want {
				t.Fatalf("unexpected length: got=%d want=%d", got, test.want)
			}
		})
	}
	requireNodeError(t, LengthOf{}, map[string]*objects.Value{"value": objects.NewValue(true)}, "string, array, or object")
}

func TestFixedLengthNodes(t *testing.T) {
	for name, test := range map[string]struct {
		node  graph.Actor
		input any
		want  int
	}{
		"string": {node: StringLength{}, input: "你a", want: 2},
		"array":  {node: ArrayLength{}, input: []any{1, 2}, want: 2},
		"object": {node: ObjectLength{}, input: map[string]any{"a": 1}, want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			output := performNode(t, test.node, map[string]*objects.Value{"value": objects.NewValue(test.input)})
			if got := objects.ValueTo[int](output["result"]); got != test.want {
				t.Fatalf("unexpected length: got=%d want=%d", got, test.want)
			}
		})
	}
}

func TestLogicComparison(t *testing.T) {
	cases := []struct {
		name     string
		operator string
		left     any
		right    any
		want     bool
	}{
		{name: "number order", operator: "gte", left: 3, right: 2, want: true},
		{name: "nan equality", operator: "eq", left: math.NaN(), right: 1, want: false},
		{name: "nan self", operator: "eq", left: math.NaN(), right: math.NaN(), want: false},
		{name: "nan inequality", operator: "ne", left: math.NaN(), right: 1, want: true},
		{name: "nan greater", operator: "gt", left: math.NaN(), right: 5, want: false},
		{name: "nan greater or equal", operator: "gte", left: math.NaN(), right: 5, want: false},
		{name: "nan less", operator: "lt", left: math.NaN(), right: 5, want: false},
		{name: "nan less or equal", operator: "lte", left: math.NaN(), right: 5, want: false},
		{name: "number equality", operator: "eq", left: 5, right: 5.0, want: true},
		{name: "number inequality", operator: "ne", left: 5, right: 5.1, want: true},
		{name: "string order", operator: "lt", left: "a", right: "b", want: true},
		{name: "string contains", operator: "contains", left: "hello world", right: "world", want: true},
		{name: "boolean equality", operator: "eq", left: true, right: true, want: true},
		{name: "bool pointer equality", operator: "eq", left: boolPtr(true), right: true, want: true},
		{name: "string pointer equality", operator: "eq", left: stringPtr("limbo"), right: "limbo", want: true},
		{name: "null equality", operator: "eq", left: nil, right: nil, want: true},
		{name: "different types", operator: "ne", left: 1, right: "1", want: true},
		{name: "array equality", operator: "eq", left: []any{1, "a"}, right: []any{1, "a"}, want: true},
		{name: "object equality", operator: "eq", left: map[string]any{"a": 1}, right: map[string]any{"a": 1}, want: true},
		{name: "array contains", operator: "contains", left: []any{map[string]any{"a": 1}}, right: map[string]any{"a": 1}, want: true},
		{name: "typed array contains", operator: "contains", left: []int{1, 2}, right: 2, want: true},
		{name: "object contains", operator: "contains", left: map[string]any{"present": nil}, right: "present", want: true},
		{name: "struct contains", operator: "contains", left: struct{ Present string }{}, right: "Present", want: true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			output := performNode(t, Logic{Operator: test.operator}, map[string]*objects.Value{
				"left": objects.NewValue(test.left), "right": objects.NewValue(test.right),
			})
			if got := objects.ValueTo[bool](output["result"]); got != test.want {
				t.Fatalf("unexpected result: got=%v want=%v", got, test.want)
			}
		})
	}
}

func TestLogicComparisonRejectsInvalidOperation(t *testing.T) {
	requireNodeError(t, Logic{Operator: "gt"}, map[string]*objects.Value{
		"left": objects.NewValue(1), "right": objects.NewValue("1"),
	}, "requires two numbers or two strings")
	requireNodeError(t, Logic{Operator: "gt"}, map[string]*objects.Value{
		"left": objects.NewValue(true), "right": objects.NewValue(false),
	}, "requires two numbers or two strings")
	requireNodeError(t, Logic{Operator: "contains"}, map[string]*objects.Value{
		"left": objects.NewValue("abc"), "right": objects.NewValue(1),
	}, "requires a string right operand")
	requireNodeError(t, Logic{Operator: "contains"}, map[string]*objects.Value{
		"left": objects.NewValue(true), "right": objects.NewValue("key"),
	}, "requires a string, array, or object left operand")
	requireNodeError(t, Logic{Operator: "contains"}, map[string]*objects.Value{
		"left": objects.NewValue(map[string]any{}), "right": objects.NewValue(1),
	}, "object contains requires a string right operand")
	requireNodeError(t, Logic{Operator: "eq"}, map[string]*objects.Value{"left": objects.NewValue(1)}, "missing input")
	requireNodeError(t, Logic{Operator: "unknown"}, nil, "unsupported logic operator")
}

func TestLogic(t *testing.T) {
	cases := []struct {
		operator string
		input    map[string]*objects.Value
		want     bool
	}{
		{operator: "and", input: map[string]*objects.Value{"left": objects.NewValue(true), "right": objects.NewValue(false)}, want: false},
		{operator: "or", input: map[string]*objects.Value{"left": objects.NewValue(false), "right": objects.NewValue(true)}, want: true},
		{operator: "not", input: map[string]*objects.Value{"left": objects.NewValue(false)}, want: true},
		{operator: "empty", input: map[string]*objects.Value{"left": objects.NewValue(map[string]any{})}, want: true},
		{operator: "empty", input: map[string]*objects.Value{"left": objects.NewValue((*string)(nil))}, want: true},
		{operator: "empty", input: map[string]*objects.Value{"left": objects.NewValue((*[]string)(nil))}, want: true},
		{operator: "empty", input: map[string]*objects.Value{"left": objects.NewValue([]string(nil))}, want: true},
	}
	for _, test := range cases {
		output := performNode(t, Logic{Operator: test.operator}, test.input)
		if got := objects.ValueTo[bool](output["result"]); got != test.want {
			t.Fatalf("operator %s: got=%v want=%v", test.operator, got, test.want)
		}
	}
	requireNodeError(t, Logic{Operator: "and"}, map[string]*objects.Value{"left": objects.NewValue(true)}, "missing input")
	notted := performNode(t, Logic{Operator: "not"}, map[string]*objects.Value{"left": objects.NewValue(1)})
	if !objects.ValueTo[bool](notted["result"]) {
		t.Fatal("wrong-type left was not treated as false")
	}
}

func TestAllAny(t *testing.T) {
	all := performNode(t, All{}, map[string]*objects.Value{
		"a": objects.NewValue(true),
		"b": objects.NewValue(true),
		"c": objects.NewValue(false),
	})
	if objects.ValueTo[bool](all["result"]) {
		t.Fatalf("expected all result to be false")
	}

	any := performNode(t, Any{}, map[string]*objects.Value{
		"a": objects.NewValue(false),
		"b": objects.NewValue(false),
		"c": objects.NewValue(true),
	})
	if !objects.ValueTo[bool](any["result"]) {
		t.Fatalf("expected any result to be true")
	}

	requireNodeError(t, All{}, nil, "at least one input")
	mixed := performNode(t, Any{}, map[string]*objects.Value{"a": objects.NewValue(true), "b": objects.NewValue(1)})
	if !objects.ValueTo[bool](mixed["result"]) {
		t.Fatal("wrong-type input was not treated as false")
	}
}

func TestBetween(t *testing.T) {
	for name, test := range map[string]struct {
		input map[string]*objects.Value
		want  bool
	}{
		"inclusive": {
			input: map[string]*objects.Value{"value": objects.NewValue(3), "min": objects.NewValue(3), "max": objects.NewValue(5), "minInclusive": objects.NewValue(true), "maxInclusive": objects.NewValue(true)},
			want:  true,
		},
		"exclusive min": {
			input: map[string]*objects.Value{"value": objects.NewValue(3), "min": objects.NewValue(3), "max": objects.NewValue(5), "minInclusive": objects.NewValue(false), "maxInclusive": objects.NewValue(true)},
			want:  false,
		},
		"exclusive max": {
			input: map[string]*objects.Value{"value": objects.NewValue(5), "min": objects.NewValue(3), "max": objects.NewValue(5), "minInclusive": objects.NewValue(true), "maxInclusive": objects.NewValue(false)},
			want:  false,
		},
	} {
		t.Run(name, func(t *testing.T) {
			output := performNode(t, Between{}, test.input)
			if got := objects.ValueTo[bool](output["result"]); got != test.want {
				t.Fatalf("unexpected result: got=%v want=%v", got, test.want)
			}
		})
	}

	output := performNode(t, Between{}, map[string]*objects.Value{"value": objects.NewValue("3"), "min": objects.NewValue(1), "max": objects.NewValue(5), "minInclusive": objects.NewValue(true), "maxInclusive": objects.NewValue(true)})
	if objects.ValueTo[bool](output["result"]) {
		t.Fatal("wrong-type value was not treated as 0")
	}
	requireNodeError(t, Between{}, map[string]*objects.Value{"value": objects.NewValue(3), "min": objects.NewValue(5), "max": objects.NewValue(1), "minInclusive": objects.NewValue(true), "maxInclusive": objects.NewValue(true)}, "must be less than or equal")
	output = performNode(t, Between{}, map[string]*objects.Value{"value": objects.NewValue(1), "min": objects.NewValue(1), "max": objects.NewValue(5), "minInclusive": objects.NewValue(1), "maxInclusive": objects.NewValue(true)})
	if objects.ValueTo[bool](output["result"]) {
		t.Fatal("wrong-type minInclusive was not treated as false")
	}
}

func TestFixedLogicNodes(t *testing.T) {
	for name, test := range map[string]struct {
		node  graph.Actor
		input map[string]*objects.Value
		want  bool
	}{
		"and":                 {node: And{}, input: map[string]*objects.Value{"left": objects.NewValue(true), "right": objects.NewValue(false)}, want: false},
		"all":                 {node: All{}, input: map[string]*objects.Value{"a": objects.NewValue(true), "b": objects.NewValue(true)}, want: true},
		"any":                 {node: Any{}, input: map[string]*objects.Value{"a": objects.NewValue(false), "b": objects.NewValue(true)}, want: true},
		"not":                 {node: Not{}, input: map[string]*objects.Value{"left": objects.NewValue(false)}, want: true},
		"equal":               {node: Equal{}, input: map[string]*objects.Value{"left": objects.NewValue(1), "right": objects.NewValue(1)}, want: true},
		"number greater than": {node: NumberGreaterThan{}, input: map[string]*objects.Value{"left": objects.NewValue(3), "right": objects.NewValue(2)}, want: true},
		"between":             {node: Between{}, input: map[string]*objects.Value{"value": objects.NewValue(3), "min": objects.NewValue(1), "max": objects.NewValue(5), "minInclusive": objects.NewValue(true), "maxInclusive": objects.NewValue(true)}, want: true},
		"string less than":    {node: StringLessThan{}, input: map[string]*objects.Value{"left": objects.NewValue("a"), "right": objects.NewValue("b")}, want: true},
		"string contains":     {node: StringContains{}, input: map[string]*objects.Value{"left": objects.NewValue("hello"), "right": objects.NewValue("ell")}, want: true},
		"array contains":      {node: ArrayContains{}, input: map[string]*objects.Value{"left": objects.NewValue([]any{1, "a"}), "right": objects.NewValue("a")}, want: true},
		"object contains":     {node: ObjectContains{}, input: map[string]*objects.Value{"left": objects.NewValue(map[string]any{"present": nil}), "right": objects.NewValue("present")}, want: true},
		"string empty":        {node: StringEmpty{}, input: map[string]*objects.Value{"value": objects.NewValue("")}, want: true},
		"array empty":         {node: ArrayEmpty{}, input: map[string]*objects.Value{"value": objects.NewValue([]any{})}, want: true},
		"object empty":        {node: ObjectEmpty{}, input: map[string]*objects.Value{"value": objects.NewValue(map[string]any{})}, want: true},
	} {
		t.Run(name, func(t *testing.T) {
			output := performNode(t, test.node, test.input)
			if got := objects.ValueTo[bool](output["result"]); got != test.want {
				t.Fatalf("unexpected result: got=%v want=%v", got, test.want)
			}
		})
	}
}

func TestSelect(t *testing.T) {
	output := performNode(t, Select{}, map[string]*objects.Value{
		"condition": objects.NewValue(true), "whenTrue": objects.NewValue("yes"), "whenFalse": objects.NewValue("no"),
	})
	if got := objects.ValueTo[string](output["result"]); got != "yes" {
		t.Fatalf("unexpected selected value: %q", got)
	}
	output = performNode(t, Select{}, map[string]*objects.Value{
		"condition": objects.NewValue("true"), "whenTrue": objects.NewValue(1), "whenFalse": objects.NewValue(0),
	})
	if got := objects.ValueTo[float64](output["result"]); got != 0 {
		t.Fatalf("wrong-type condition: got=%v want=0", got)
	}
}

func boolPtr(value bool) *bool { return &value }

func stringPtr(value string) *string { return &value }
