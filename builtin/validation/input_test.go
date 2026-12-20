package validation

import (
	"math"
	"reflect"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestValueEqualComparesNestedNumbers(t *testing.T) {
	left := map[string]any{"user": map[string]any{"n": 1}}
	right := map[string]any{"user": map[string]any{"n": float64(1)}}
	if !ValueEqual(left, right) {
		t.Fatal("nested int and float64 were not equal")
	}
	if !ValueEqual([]any{1, map[string]any{"n": 2}}, []any{float64(1), map[string]any{"n": float64(2)}}) {
		t.Fatal("numbers inside an array were not equal")
	}
	if ValueEqual(map[string]any(nil), map[string]any{}) || ValueEqual([]any(nil), []any{}) {
		t.Fatal("nil and empty containers were equal")
	}
	if ValueEqual(map[string]any{"n": 1}, map[string]any{"n": float64(1), "extra": true}) {
		t.Fatal("maps with different keys were equal")
	}
	if !ValueEqual(map[string]any{"n": float64(1)}, nestedCount{N: 1}) {
		t.Fatal("map and struct with the same object field were not equal")
	}
	if !ValueEqual([]any(nil), []int(nil)) || !ValueEqual(map[string]any(nil), map[string]int(nil)) {
		t.Fatal("nil containers of different Go types were not equal")
	}
}

type nestedCount struct {
	N int `json:"n"`
}

func TestRequireInput(t *testing.T) {
	value := objects.NewValue("ok")
	result, err := RequireInput(map[string]*objects.Value{"value": value}, "value")
	if err != nil || result != value {
		t.Fatalf("unexpected result: value=%#v err=%v", result, err)
	}
	if _, err := RequireInput(nil, "value"); err == nil || err.Error() != `missing input "value"` {
		t.Fatalf("unexpected missing error: %v", err)
	}
}

func TestRequireValueType(t *testing.T) {
	result, err := RequireValueType[int]("value", objects.NewValue(3), "number")
	if err != nil || result != 3 {
		t.Fatalf("unexpected typed result: value=%d err=%v", result, err)
	}
	if _, err := RequireValueType[int]("value", objects.NewValue("x"), "number"); err == nil {
		t.Fatal("expected type error")
	}
}

func TestRequireInputType(t *testing.T) {
	result, err := RequireInputType[string](map[string]*objects.Value{"value": objects.NewValue("ok")}, "value", "string")
	if err != nil || result != "ok" {
		t.Fatalf("unexpected typed result: value=%q err=%v", result, err)
	}
	if _, err := RequireInputType[string](map[string]*objects.Value{"value": objects.NewValue(1)}, "value", "string"); err == nil {
		t.Fatal("expected type error")
	}
}

func TestInputOrZeroUsesZeroForWrongType(t *testing.T) {
	result, err := InputOrZero[string](map[string]*objects.Value{"value": objects.NewValue(1)}, "value")
	if err != nil || result != "" {
		t.Fatalf("unexpected zero string: value=%q err=%v", result, err)
	}
	number, err := InputOrZero[float64](map[string]*objects.Value{"value": objects.NewValue("x")}, "value")
	if err != nil || number != 0 {
		t.Fatalf("unexpected zero number: value=%v err=%v", number, err)
	}
	if _, err := InputOrZero[string](nil, "value"); err == nil || err.Error() != `missing input "value"` {
		t.Fatalf("unexpected missing error: %v", err)
	}
}

func TestRequireNonBlankStringInputPreservesValue(t *testing.T) {
	result, err := RequireNonBlankStringInput(map[string]*objects.Value{"value": objects.NewValue(" key ")}, "value")
	if err != nil || result != " key " {
		t.Fatalf("unexpected string result: value=%q err=%v", result, err)
	}
	if _, err := RequireNonBlankStringInput(map[string]*objects.Value{"value": objects.NewValue(" \t")}, "value"); err == nil {
		t.Fatal("expected blank string error")
	}
}

func TestIntFieldKeepsNegativesAndClampsAboveInt(t *testing.T) {
	negative, err := IntField(reflect.ValueOf(map[string]any{"n": float64(-1)}), "n")
	if err != nil || negative != -1 {
		t.Fatalf("negative: %d %v", negative, err)
	}
	clamped, err := IntField(reflect.ValueOf(map[string]any{"n": float64(math.MaxInt)}), "n")
	if err != nil || clamped != math.MaxInt {
		t.Fatalf("upper bound: %d %v", clamped, err)
	}
}
