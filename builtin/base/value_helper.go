package base

import (
	"fmt"
	"math"
	"reflect"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

func requireNonNegativeIntegerInput(input map[string]*objects.Value, key string) (int, error) {
	value, err := validation.InputOrZero[float64](input, key)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("input %q must be a number", key)
	}
	value = math.Trunc(value)
	if value < 0 {
		return 0, nil
	}
	if value > float64(math.MaxInt) {
		return math.MaxInt, nil
	}
	return int(value), nil
}

func requireArrayInput(input map[string]*objects.Value, key string) (reflect.Value, error) {
	value, err := validation.RequireInput(input, key)
	if err != nil {
		return reflect.Value{}, err
	}
	array, err := requireArrayValue(fmt.Sprintf("input %q", key), value)
	if err != nil {
		return reflect.ValueOf([]any{}), nil
	}
	return array, nil
}

func requireArrayValue(label string, value *objects.Value) (reflect.Value, error) {
	array := validation.DereferenceValue(objects.ValueTo[any](value))
	if !array.IsValid() || (array.Kind() != reflect.Slice && array.Kind() != reflect.Array) {
		return reflect.Value{}, fmt.Errorf("%s must be of type array", label)
	}
	return array, nil
}

func requireObjectInput(input map[string]*objects.Value, key string) (reflect.Value, error) {
	value, err := validation.RequireInput(input, key)
	if err != nil {
		return reflect.Value{}, err
	}
	return requireObjectValue(fmt.Sprintf("input %q", key), value)
}

func requireObjectValue(label string, value *objects.Value) (reflect.Value, error) {
	object := validation.DereferenceValue(objects.ValueTo[any](value))
	if !validation.IsObjectValue(object) {
		return reflect.Value{}, fmt.Errorf("%s must be of type object", label)
	}
	return object, nil
}
