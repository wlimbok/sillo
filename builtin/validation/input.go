package validation

import (
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/wlimbok/sillo/internal/objects"
)

// RequireInput checks that an input key exists and has a non-nil Value.
func RequireInput(input map[string]*objects.Value, key string) (*objects.Value, error) {
	value, exists := input[key]
	if !exists || value == nil {
		return nil, fmt.Errorf("missing input %q", key)
	}
	return value, nil
}

// RequireInputType reads a required input and converts it to the requested Go type.
func RequireInputType[T any](input map[string]*objects.Value, key, typeName string) (T, error) {
	value, err := RequireInput(input, key)
	if err != nil {
		var zero T
		return zero, err
	}
	return RequireValueType[T](fmt.Sprintf("input %q", key), value, typeName)
}

// RequireValueType 把 Value 转成目标类型，错误带上 label。nil slice、nil map 和 nil interface 是该类型的零值，不是类型错误。调用方再按自己的规则处理这个空值。
// RequireValueType converts a Value to the requested Go type with a labeled error. A nil slice, nil map, or nil interface is the zero value of that type, not a type error. The caller applies its own rule to that empty value.
func RequireValueType[T any](label string, value *objects.Value, typeName string) (T, error) {
	if value != nil && value.IsNil() {
		switch reflect.TypeFor[T]().Kind() {
		case reflect.Slice, reflect.Map, reflect.Interface:
			var zero T
			return zero, nil
		}
	}
	result, err := objects.RequireValue[T](value)
	if err != nil {
		var zero T
		return zero, fmt.Errorf("%s must be of type %s: %w", label, typeName, err)
	}
	return result, nil
}

// InputOrZero 读取 input 里的 key 并转成 T。值存在但类型不是 T 时返回 T 的零值，不算失败。缺少输入仍然失败。
// InputOrZero reads key from input and converts it to T. A present value of another type returns the zero T and is not a failure. A missing input is still an error.
func InputOrZero[T any](input map[string]*objects.Value, key string) (T, error) {
	var zero T
	value, err := RequireInput(input, key)
	if err != nil {
		return zero, err
	}
	result, err := objects.RequireValue[T](value)
	if err != nil {
		return zero, nil
	}
	return result, nil
}

// RequireNonBlankStringInput reads a required string input and rejects blank text.
func RequireNonBlankStringInput(input map[string]*objects.Value, key string) (string, error) {
	result, err := RequireInputType[string](input, key, "string")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(result) == "" {
		return "", fmt.Errorf("input %q is required", key)
	}
	return result, nil
}

// ApplyDefaults 在 input 缺少 key 或值为 nil 时写入默认值，不修改原 map。零值也会写入。
// ApplyDefaults writes defaults when a key is absent or nil, without changing the original map. Zero values are written too.
func ApplyDefaults(input map[string]*objects.Value, defaults map[string]*objects.Value) map[string]*objects.Value {
	merged := maps.Clone(input)
	if merged == nil {
		merged = map[string]*objects.Value{}
	}
	for key, value := range defaults {
		current := merged[key]
		if current != nil && !current.IsNil() {
			continue
		}
		merged[key] = value
	}
	return merged
}
