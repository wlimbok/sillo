package base

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// Calculate 按 config operator 做数值运算。支持 neg、abs、floor、ceil、round，以及 add、sub、mul、div、mod、pow、min、max。
// Calculate performs the numeric operation named by config operator. It supports neg, abs, floor, ceil, round, and add, sub, mul, div, mod, pow, min, max.
//
// operator 是运算种类，不是输入。left 和 right 不在这个结构体上提供默认值，调用前由外层合并。
// operator selects the operation and is not an input. left and right are not defaults on this struct. The caller merges those defaults before the call.
//
// 除以 0、对 0 取余，或结果不是有限数字时失败。一元运算不读取 right。
// Division by zero, remainder by zero, or a non-finite result fails. A unary operation does not read right.
type Calculate struct {
	Operator string `json:"operator"`
}

func (n Calculate) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	left, err := validation.InputOrZero[float64](input, "left")
	if err != nil {
		return nil, err
	}
	var result float64
	switch n.Operator {
	case "neg":
		result = -left
	case "abs":
		result = math.Abs(left)
	case "floor":
		result = math.Floor(left)
	case "ceil":
		result = math.Ceil(left)
	case "round":
		result = math.Round(left)
	case "add", "sub", "mul", "div", "mod", "pow", "min", "max":
		right, err := validation.InputOrZero[float64](input, "right")
		if err != nil {
			return nil, err
		}
		switch n.Operator {
		case "add":
			result = left + right
		case "sub":
			result = left - right
		case "mul":
			result = left * right
		case "div":
			if right == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			result = left / right
		case "mod":
			if right == 0 {
				return nil, fmt.Errorf("modulus by zero")
			}
			result = math.Mod(left, right)
		case "pow":
			result = math.Pow(left, right)
		case "min":
			result = min(left, right)
		case "max":
			result = max(left, right)
		}
	default:
		return nil, fmt.Errorf("unsupported calculation operator %q", n.Operator)
	}
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return nil, fmt.Errorf("calculation result is not a finite number")
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// Negate 返回 left 的相反数。
// Negate returns the negation of left.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效输入。结果不是有限数字时失败。
// 0 is a valid input. A non-finite result fails.
type Negate struct {
	Left float64 `json:"left,omitempty"`
}

func (n Negate) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Calculate{Operator: "neg"}.Perform(ctx, input)
}

// Abs 返回 left 的绝对值。
// Abs returns the absolute value of left.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效输入。结果不是有限数字时失败。
// 0 is a valid input. A non-finite result fails.
type Abs struct {
	Left float64 `json:"left,omitempty"`
}

func (n Abs) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Calculate{Operator: "abs"}.Perform(ctx, input)
}

// Floor 返回不大于 left 的最大整数。
// Floor returns the greatest integer not greater than left.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效输入。结果不是有限数字时失败。
// 0 is a valid input. A non-finite result fails.
type Floor struct {
	Left float64 `json:"left,omitempty"`
}

func (n Floor) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Calculate{Operator: "floor"}.Perform(ctx, input)
}

// Ceil 返回不小于 left 的最小整数。
// Ceil returns the least integer not less than left.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效输入。结果不是有限数字时失败。
// 0 is a valid input. A non-finite result fails.
type Ceil struct {
	Left float64 `json:"left,omitempty"`
}

func (n Ceil) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Calculate{Operator: "ceil"}.Perform(ctx, input)
}

// Round 按四舍五入返回最接近的整数。
// Round returns the nearest integer, rounding halves away from zero through the usual round rule.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效输入。结果不是有限数字时失败。
// 0 is a valid input. A non-finite result fails.
type Round struct {
	Left float64 `json:"left,omitempty"`
}

func (n Round) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Calculate{Operator: "round"}.Perform(ctx, input)
}

// Add 返回 left 与 right 的和。
// Add returns the sum of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Add struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Add) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "add"}.Perform(ctx, input)
}

// Subtract 返回 left 减去 right。
// Subtract returns left minus right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Subtract struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Subtract) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "sub"}.Perform(ctx, input)
}

// Multiply 返回 left 与 right 的积。
// Multiply returns the product of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Multiply struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Multiply) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "mul"}.Perform(ctx, input)
}

// Divide 返回 left 除以 right。
// Divide returns left divided by right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。right 为 0 时失败。
// 0 is a real operand and is not treated as omission. It fails when right is 0.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Divide struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Divide) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "div"}.Perform(ctx, input)
}

// Modulo 返回 left 对 right 取余。
// Modulo returns the remainder of left divided by right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。right 为 0 时失败。
// 0 is a real operand and is not treated as omission. It fails when right is 0.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Modulo struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Modulo) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "mod"}.Perform(ctx, input)
}

// Power 返回 left 的 right 次方。
// Power returns left raised to the power right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Power struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Power) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "pow"}.Perform(ctx, input)
}

// Minimum 返回 left 和 right 中较小的一个。
// Minimum returns the smaller of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Minimum struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Minimum) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "min"}.Perform(ctx, input)
}

// Maximum 返回 left 和 right 中较大的一个。
// Maximum returns the larger of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 0 是有效运算数，不会被当成没传。结果不是有限数字时失败。
// 0 is a real operand and is not treated as omission. A non-finite result fails.
//
// 可以把不变的那个运算数写在 config 里，另一个用连线传入。
// Put the operand that does not change in config and pass the other one through a wire.
type Maximum struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n Maximum) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Calculate{Operator: "max"}.Perform(ctx, input)
}

// LengthOf 返回字符串、数组或对象 value 的长度。字符串按 Unicode 码点计数，对象按字段数计数。
// LengthOf returns the length of a string, array, or object value. A string is counted in Unicode code points, and an object is counted by its fields.
//
// 它没有 config。value 必须由 input 提供，因为这个节点要同时接受三种形状，不能用一个字段的零值代表它们。
// It has no config. value must be supplied as input, because the node accepts three shapes and one field's zero value cannot stand for all of them.
//
// 其他类型会失败。
// Any other type fails.
type LengthOf struct{}

func (n LengthOf) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	length, ok := validation.ValueLength(objects.ValueTo[any](value))
	if !ok {
		return nil, fmt.Errorf("input %q must be a string, array, or object", "value")
	}
	return map[string]*objects.Value{"result": objects.NewValue(length)}, nil
}

// StringLength 返回字符串的 Unicode 码点长度。
// StringLength returns the length of a string in Unicode code points.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空字符串的长度是 0。没传 value 时用的就是空字符串，所以结果是 0，而不是缺少输入。
// An empty string has length 0. An omitted value uses the empty string, so the result is 0 rather than a missing-input error.
type StringLength struct {
	Value string `json:"value,omitempty"`
}

func (n StringLength) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.InputOrZero[string](input, "value")
	if err != nil {
		return nil, err
	}
	length, _ := validation.ValueLength(value)
	return map[string]*objects.Value{"result": objects.NewValue(length)}, nil
}

// ArrayLength 返回数组的元素个数。
// ArrayLength returns the number of items in an array.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// value 不是数组时按空数组计算。
// A value that is not an array is treated as an empty array.
type ArrayLength struct {
	Value any `json:"value,omitempty"`
}

func (n ArrayLength) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := requireArrayInput(input, "value")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value.Len())}, nil
}

// ObjectLength 返回对象的顶层字段数。
// ObjectLength returns the number of top-level fields in an object.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 不递归计算嵌套字段。
// Nested fields are not counted recursively.
type ObjectLength struct {
	Value any `json:"value,omitempty"`
}

func (n ObjectLength) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := requireObjectInput(input, "value")
	if err != nil {
		return nil, err
	}
	length, _ := validation.ValueLength(value.Interface())
	return map[string]*objects.Value{"result": objects.NewValue(length)}, nil
}

// Logic 按 config operator 做布尔运算或比较。支持 not、and、or、empty、eq、ne、gt、gte、lt、lte、contains。
// Logic performs the boolean operation or comparison named by config operator. It supports not, and, or, empty, eq, ne, gt, gte, lt, lte, and contains.
//
// operator 不是输入。left 和 right 不在这个节点上提供默认值，调用前由外层合并。
// operator is not an input. left and right are not defaults on this node; they are merged before the call.
//
// 两侧类型不能比较时失败，而不是返回 false。
// It fails when the two sides cannot be compared, rather than returning false.
type Logic struct {
	Operator string `json:"operator"`
}

func (n Logic) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	switch n.Operator {
	case "not":
		left, err := validation.InputOrZero[bool](input, "left")
		if err != nil {
			return nil, err
		}
		return map[string]*objects.Value{"result": objects.NewValue(!left)}, nil
	case "and", "or":
		left, err := validation.InputOrZero[bool](input, "left")
		if err != nil {
			return nil, err
		}
		right, err := validation.InputOrZero[bool](input, "right")
		if err != nil {
			return nil, err
		}
		if n.Operator == "and" {
			return map[string]*objects.Value{"result": objects.NewValue(left && right)}, nil
		}
		return map[string]*objects.Value{"result": objects.NewValue(left || right)}, nil
	case "empty":
		left, err := validation.RequireInput(input, "left")
		if err != nil {
			return nil, err
		}
		result, ok := validation.ValueEmpty(objects.ValueTo[any](left))
		if !ok {
			return nil, fmt.Errorf("operator %q requires null, string, array, or object", n.Operator)
		}
		return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
	case "eq", "ne", "gt", "gte", "lt", "lte", "contains":
	default:
		return nil, fmt.Errorf("unsupported logic operator %q", n.Operator)
	}

	leftValue, err := validation.RequireInput(input, "left")
	if err != nil {
		return nil, err
	}
	rightValue, err := validation.RequireInput(input, "right")
	if err != nil {
		return nil, err
	}
	left := objects.ValueTo[any](leftValue)
	right := objects.ValueTo[any](rightValue)
	// 两侧都是数字且含 NaN 时，相等和大小比较都是 false，只有 ne 是 true。这不是错误。
	// When both sides are numbers and either is NaN, equality and ordering are false, and only ne is true. This is not an error.
	if n.Operator != "contains" {
		leftNumber, leftOK := validation.NumberValue(left)
		rightNumber, rightOK := validation.NumberValue(right)
		if leftOK && rightOK && (math.IsNaN(leftNumber) || math.IsNaN(rightNumber)) {
			return map[string]*objects.Value{"result": objects.NewValue(n.Operator == "ne")}, nil
		}
	}
	var result bool
	switch n.Operator {
	case "eq", "ne":
		result = validation.ValueEqual(left, right)
		if n.Operator == "ne" {
			result = !result
		}
	case "gt", "gte", "lt", "lte":
		order, ok := compareOrder(left, right)
		if !ok {
			return nil, fmt.Errorf("operator %q requires two numbers or two strings", n.Operator)
		}
		switch n.Operator {
		case "gt":
			result = order > 0
		case "gte":
			result = order >= 0
		case "lt":
			result = order < 0
		case "lte":
			result = order <= 0
		}
	case "contains":
		result, err = containsValue(left, right)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported logic operator %q", n.Operator)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// And 返回 left 和 right 的逻辑与。
// And returns the logical conjunction of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// false 是有效输入。两边都会读取，没有短路。
// false is a valid input. Both sides are read; there is no short-circuit.
type And struct {
	Left  bool `json:"left,omitempty"`
	Right bool `json:"right,omitempty"`
}

func (n And) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Logic{Operator: "and"}.Perform(ctx, input)
}

// Or 返回 left 和 right 的逻辑或。
// Or returns the logical disjunction of left and right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// false 是有效输入。两边都会读取，没有短路。
// false is a valid input. Both sides are read; there is no short-circuit.
type Or struct {
	Left  bool `json:"left,omitempty"`
	Right bool `json:"right,omitempty"`
}

func (n Or) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Logic{Operator: "or"}.Perform(ctx, input)
}

// All 在每一个布尔输入都为 true 时返回 true。
// All returns true when every boolean input is true.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 至少要有一个输入，否则失败。字段名只用来得到稳定顺序，不参与逻辑。
// At least one input is required, otherwise it fails. Field names only produce a stable order and do not affect the result.
type All struct{}

func (n All) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return logicFold(input, true)
}

// Any 在任何一个布尔输入为 true 时返回 true。
// Any returns true when any boolean input is true.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 至少要有一个输入，否则失败。
// At least one input is required, otherwise it fails.
type Any struct{}

func (n Any) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return logicFold(input, false)
}

func logicFold(input map[string]*objects.Value, all bool) (map[string]*objects.Value, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("logic fold requires at least one input")
	}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := all
	for _, key := range keys {
		value, err := validation.InputOrZero[bool](input, key)
		if err != nil {
			return nil, err
		}
		if all {
			result = result && value
		} else {
			result = result || value
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// Not 返回 left 的逻辑非。
// Not returns the logical negation of left.
//
// left 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 没传 left 时默认 false，结果是 true。这是零值规则，不是特殊的默认真。
// An omitted left defaults to false, so the result is true. That follows the zero-value rule; it is not a special default of true.
type Not struct {
	Left bool `json:"left,omitempty"`
}

func (n Not) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left": objects.NewValue(n.Left),
	})
	return Logic{Operator: "not"}.Perform(ctx, input)
}

// Equal 判断 left 和 right 是否相等。
// Equal reports whether left and right are equal.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 数字和字符串按值比较，其他 JSON 值按结构比较。类型完全对不上时结果是 false，不会失败。
// Numbers and strings compare by value. Other JSON values compare by structure. Completely different types return false and do not fail.
type Equal struct {
	Left  any `json:"left,omitempty"`
	Right any `json:"right,omitempty"`
}

func (n Equal) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Logic{Operator: "eq"}.Perform(ctx, input)
}

// NotEqual 判断 left 和 right 是否不相等。
// NotEqual reports whether left and right differ.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 数字和字符串按值比较，其他 JSON 值按结构比较。类型完全对不上时结果是 true，不会失败。
// Numbers and strings compare by value. Other JSON values compare by structure. Completely different types return true and do not fail.
type NotEqual struct {
	Left  any `json:"left,omitempty"`
	Right any `json:"right,omitempty"`
}

func (n NotEqual) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return Logic{Operator: "ne"}.Perform(ctx, input)
}

// NumberGreaterThan 判断数值 left 是否大于 right。
// NumberGreaterThan reports whether numeric left is greater than right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是数字，否则失败。0 会参与比较。
// Both sides must be numbers, otherwise it fails. 0 takes part in the comparison.
type NumberGreaterThan struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n NumberGreaterThan) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareNumberInputs(input, func(left, right float64) bool { return left > right })
}

// NumberGreaterOrEqual 判断数值 left 是否大于或等于 right。
// NumberGreaterOrEqual reports whether numeric left is greater than or equal to right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是数字，否则失败。0 会参与比较。
// Both sides must be numbers, otherwise it fails. 0 takes part in the comparison.
type NumberGreaterOrEqual struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n NumberGreaterOrEqual) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareNumberInputs(input, func(left, right float64) bool { return left >= right })
}

// NumberLessThan 判断数值 left 是否小于 right。
// NumberLessThan reports whether numeric left is less than right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是数字，否则失败。0 会参与比较。
// Both sides must be numbers, otherwise it fails. 0 takes part in the comparison.
type NumberLessThan struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n NumberLessThan) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareNumberInputs(input, func(left, right float64) bool { return left < right })
}

// NumberLessOrEqual 判断数值 left 是否小于或等于 right。
// NumberLessOrEqual reports whether numeric left is less than or equal to right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是数字，否则失败。0 会参与比较。
// Both sides must be numbers, otherwise it fails. 0 takes part in the comparison.
type NumberLessOrEqual struct {
	Left  float64 `json:"left,omitempty"`
	Right float64 `json:"right,omitempty"`
}

func (n NumberLessOrEqual) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareNumberInputs(input, func(left, right float64) bool { return left <= right })
}

// Between 判断 value 是否落在 min 和 max 之间。
// Between reports whether value lies between min and max.
//
// value、min、max、minInclusive 和 maxInclusive 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value, min, max, minInclusive, and maxInclusive are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// minInclusive 或 maxInclusive 为 false 表示这一侧是开区间，不是没传。min 大于 max 时失败。
// A false minInclusive or maxInclusive makes that side an open bound. It does not mean the flag was omitted. It fails when min is greater than max.
type Between struct {
	Value        float64 `json:"value,omitempty"`
	Min          float64 `json:"min,omitempty"`
	Max          float64 `json:"max,omitempty"`
	MinInclusive bool    `json:"minInclusive,omitempty"`
	MaxInclusive bool    `json:"maxInclusive,omitempty"`
}

func (n Between) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value":        objects.NewValue(n.Value),
		"min":          objects.NewValue(n.Min),
		"max":          objects.NewValue(n.Max),
		"minInclusive": objects.NewValue(n.MinInclusive),
		"maxInclusive": objects.NewValue(n.MaxInclusive),
	})
	value, err := validation.InputOrZero[float64](input, "value")
	if err != nil {
		return nil, err
	}
	minValue, err := validation.InputOrZero[float64](input, "min")
	if err != nil {
		return nil, err
	}
	maxValue, err := validation.InputOrZero[float64](input, "max")
	if err != nil {
		return nil, err
	}
	minInclusive, err := validation.InputOrZero[bool](input, "minInclusive")
	if err != nil {
		return nil, err
	}
	maxInclusive, err := validation.InputOrZero[bool](input, "maxInclusive")
	if err != nil {
		return nil, err
	}
	if minValue > maxValue {
		return nil, fmt.Errorf("input %q must be less than or equal to input %q", "min", "max")
	}
	lowerOK := value > minValue
	if minInclusive {
		lowerOK = value >= minValue
	}
	upperOK := value < maxValue
	if maxInclusive {
		upperOK = value <= maxValue
	}
	return map[string]*objects.Value{"result": objects.NewValue(lowerOK && upperOK)}, nil
}

// StringGreaterThan 按字典序判断 left 是否大于 right，比较的不是数字的数值。
// StringGreaterThan reports whether left is lexicographically greater than right, not by numeric value.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是字符串。比较使用 Go 的字符串序。
// Both sides must be strings. The comparison uses Go's string order.
type StringGreaterThan struct {
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n StringGreaterThan) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareStringInputs(input, func(order int) bool { return order > 0 })
}

// StringGreaterOrEqual 按字典序判断 left 是否大于或等于 right，比较的不是数字的数值。
// StringGreaterOrEqual reports whether left is lexicographically greater than or equal to right, not by numeric value.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是字符串。比较使用 Go 的字符串序。
// Both sides must be strings. The comparison uses Go's string order.
type StringGreaterOrEqual struct {
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n StringGreaterOrEqual) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareStringInputs(input, func(order int) bool { return order >= 0 })
}

// StringLessThan 按字典序判断 left 是否小于 right，比较的不是数字的数值。
// StringLessThan reports whether left is lexicographically less than right, not by numeric value.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是字符串。比较使用 Go 的字符串序。
// Both sides must be strings. The comparison uses Go's string order.
type StringLessThan struct {
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n StringLessThan) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareStringInputs(input, func(order int) bool { return order < 0 })
}

// StringLessOrEqual 按字典序判断 left 是否小于或等于 right，比较的不是数字的数值。
// StringLessOrEqual reports whether left is lexicographically less than or equal to right, not by numeric value.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 两侧都必须是字符串。比较使用 Go 的字符串序。
// Both sides must be strings. The comparison uses Go's string order.
type StringLessOrEqual struct {
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n StringLessOrEqual) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	return compareStringInputs(input, func(order int) bool { return order <= 0 })
}

// StringContains 判断 left 是否包含子串 right。
// StringContains reports whether left contains the substring right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// right 为空字符串时结果为 true。
// An empty right returns true.
type StringContains struct {
	Left  string `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n StringContains) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	left, err := validation.InputOrZero[string](input, "left")
	if err != nil {
		return nil, err
	}
	right, err := validation.InputOrZero[string](input, "right")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strings.Contains(left, right))}, nil
}

// ArrayContains 判断数组 left 是否含有值 right。
// ArrayContains reports whether array left contains the value right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 比较和值相等用同一套规则。找不到时返回 false，不失败。
// Comparison uses the same rule as value equality. A missing value returns false and does not fail.
type ArrayContains struct {
	Left  any `json:"left,omitempty"`
	Right any `json:"right,omitempty"`
}

func (n ArrayContains) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	left, err := requireArrayInput(input, "left")
	if err != nil {
		return nil, err
	}
	right, err := validation.RequireInput(input, "right")
	if err != nil {
		return nil, err
	}
	rightValue := objects.ValueTo[any](right)
	for index := 0; index < left.Len(); index++ {
		if validation.ValueEqual(left.Index(index).Interface(), rightValue) {
			return map[string]*objects.Value{"result": objects.NewValue(true)}, nil
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(false)}, nil
}

// ObjectContains 判断对象 left 是否含有字段 right。
// ObjectContains reports whether object left contains the field right.
//
// left 和 right 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// left and right are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// right 必须是字符串字段名，只看顶层。
// right must be a string field name, and only the top level is considered.
type ObjectContains struct {
	Left  any    `json:"left,omitempty"`
	Right string `json:"right,omitempty"`
}

func (n ObjectContains) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	left, err := requireObjectInput(input, "left")
	if err != nil {
		return nil, err
	}
	right, err := validation.InputOrZero[string](input, "right")
	if err != nil {
		return nil, err
	}
	result, err := objectContainsKey(left, right)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// StringEmpty 判断 value 是否为空字符串。
// StringEmpty reports whether value is the empty string.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 没传 value 时默认是空字符串，所以结果为 true。只含空白的字符串不是空。
// An omitted value defaults to the empty string, so the result is true. A string that contains only whitespace is not empty.
type StringEmpty struct {
	Value string `json:"value,omitempty"`
}

func (n StringEmpty) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.InputOrZero[string](input, "value")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value == "")}, nil
}

// ArrayEmpty 判断 value 是否为空数组。
// ArrayEmpty reports whether value is an empty array.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 不是数组时按空数组计算，结果为 true。
// A value that is not an array is treated as an empty array, so the result is true.
type ArrayEmpty struct {
	Value any `json:"value,omitempty"`
}

func (n ArrayEmpty) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := requireArrayInput(input, "value")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value.Len() == 0)}, nil
}

// ObjectEmpty 判断 value 是否没有顶层字段。
// ObjectEmpty reports whether value has no top-level fields.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 不是对象时失败。
// It fails when value is not an object.
type ObjectEmpty struct {
	Value any `json:"value,omitempty"`
}

func (n ObjectEmpty) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := requireObjectInput(input, "value")
	if err != nil {
		return nil, err
	}
	length, _ := validation.ValueLength(value.Interface())
	return map[string]*objects.Value{"result": objects.NewValue(length == 0)}, nil
}

func compareNumberInputs(input map[string]*objects.Value, compare func(float64, float64) bool) (map[string]*objects.Value, error) {
	left, err := validation.InputOrZero[float64](input, "left")
	if err != nil {
		return nil, err
	}
	right, err := validation.InputOrZero[float64](input, "right")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(compare(left, right))}, nil
}

func compareStringInputs(input map[string]*objects.Value, compare func(int) bool) (map[string]*objects.Value, error) {
	left, err := validation.InputOrZero[string](input, "left")
	if err != nil {
		return nil, err
	}
	right, err := validation.InputOrZero[string](input, "right")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(compare(strings.Compare(left, right)))}, nil
}

func objectContainsKey(object reflect.Value, key string) (bool, error) {
	switch object.Kind() {
	case reflect.Map:
		mapKey := reflect.ValueOf(key)
		if mapKey.Type().ConvertibleTo(object.Type().Key()) {
			return object.MapIndex(mapKey.Convert(object.Type().Key())).IsValid(), nil
		}
		return false, nil
	case reflect.Struct:
		_, exists := validation.ObjectField(object, key)
		return exists, nil
	default:
		return false, fmt.Errorf("input %q must be of type object", "left")
	}
}

func compareOrder(left, right any) (int, bool) {
	if leftString, ok := validation.StringValue(left); ok {
		rightString, ok := validation.StringValue(right)
		if !ok {
			return 0, false
		}
		return strings.Compare(leftString, rightString), true
	}
	leftNumber, ok := validation.NumberValue(left)
	if !ok {
		return 0, false
	}
	rightNumber, ok := validation.NumberValue(right)
	if !ok {
		return 0, false
	}
	switch {
	case leftNumber < rightNumber:
		return -1, true
	case leftNumber > rightNumber:
		return 1, true
	default:
		return 0, true
	}
}

func containsValue(left, right any) (bool, error) {
	if leftString, ok := validation.StringValue(left); ok {
		rightString, ok := validation.StringValue(right)
		if !ok {
			return false, fmt.Errorf("string contains requires a string right operand")
		}
		return strings.Contains(leftString, rightString), nil
	}
	v := validation.DereferenceValue(left)
	if !v.IsValid() {
		return false, fmt.Errorf("operator %q requires a string, array, or object left operand", "contains")
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		for index := 0; index < v.Len(); index++ {
			if validation.ValueEqual(v.Index(index).Interface(), right) {
				return true, nil
			}
		}
		return false, nil
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return false, fmt.Errorf("operator %q requires a string, array, or object left operand", "contains")
		}
		key, ok := validation.StringValue(right)
		if !ok {
			return false, fmt.Errorf("object contains requires a string right operand")
		}
		mapKey := reflect.ValueOf(key)
		if mapKey.Type().ConvertibleTo(v.Type().Key()) {
			return v.MapIndex(mapKey.Convert(v.Type().Key())).IsValid(), nil
		}
		return false, nil
	case reflect.Struct:
		key, ok := validation.StringValue(right)
		if !ok {
			return false, fmt.Errorf("object contains requires a string right operand")
		}
		_, exists := validation.ObjectField(v, key)
		return exists, nil
	default:
		return false, fmt.Errorf("operator %q requires a string, array, or object left operand", "contains")
	}
}

// Select 在 condition 为 true 时返回 whenTrue，否则返回 whenFalse。
// Select returns whenTrue when condition is true, and whenFalse otherwise.
//
// condition、whenTrue 和 whenFalse 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// condition, whenTrue, and whenFalse are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 只读取选中的那一侧。condition 的 false 会选中 whenFalse。没被选中的那一侧可以不存在。
// Only the selected side is read. A false condition selects whenFalse. The side that is not selected does not have to exist.
type Select struct {
	Condition bool `json:"condition,omitempty"`
	WhenTrue  any  `json:"whenTrue,omitempty"`
	WhenFalse any  `json:"whenFalse,omitempty"`
}

func (n Select) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"condition": objects.NewValue(n.Condition),
		"whenTrue":  objects.NewValue(n.WhenTrue),
		"whenFalse": objects.NewValue(n.WhenFalse),
	})
	condition, err := validation.InputOrZero[bool](input, "condition")
	if err != nil {
		return nil, err
	}
	key := "whenFalse"
	if condition {
		key = "whenTrue"
	}
	value, err := validation.RequireInput(input, key)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": value}, nil
}
