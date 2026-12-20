package base

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// ArrayFrom 按输入字段名的字典序组成数组，result 是值，keys 是对应的字段名。
// ArrayFrom builds an array from the inputs in field-name order. result holds the values and keys holds the matching field names.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 字段名决定顺序。null 也会占一个位置。没有输入时得到空数组和空键列表。
// Field names decide the order. null still occupies a position. No inputs produce an empty array and an empty key list.
type ArrayFrom struct{}

func (n ArrayFrom) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := make([]any, len(keys))
	for index, key := range keys {
		value, err := validation.RequireInput(input, key)
		if err != nil {
			return nil, err
		}
		result[index] = objects.ValueTo[any](value)
	}
	return map[string]*objects.Value{
		"result": objects.NewValue(result),
		"keys":   objects.NewValue(keys),
	}, nil
}

// ArrayGetItem 读取数组从 0 开始的 index，写入 result。
// ArrayGetItem reads the zero-based index of an array into result.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 越界失败。index 的 0 是第一项，不是没传。小数向 0 取整，负数当 0。
// An index outside the array fails. A zero index is the first item, not an omission. A fractional index is truncated toward zero, and a negative index is treated as 0.
type ArrayGetItem struct {
	Array any     `json:"array,omitempty"`
	Index float64 `json:"index,omitempty"`
}

func (n ArrayGetItem) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"index": objects.NewValue(n.Index),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	index, err := requireNonNegativeIntegerInput(input, "index")
	if err != nil {
		return nil, err
	}
	if index >= array.Len() {
		return nil, fmt.Errorf("array index %d is out of range", index)
	}
	return map[string]*objects.Value{"result": objects.NewValue(array.Index(index).Interface())}, nil
}

// ArraySetItem 返回一份新数组，index 位置被替换成 value。
// ArraySetItem returns a new array with the item at index replaced by value.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 越界失败，不会自动加长。小数向 0 取整，负数当 0。
// An index outside the array fails. The array is not extended. A fractional index is truncated toward zero, and a negative index is treated as 0.
type ArraySetItem struct {
	Array any     `json:"array,omitempty"`
	Index float64 `json:"index,omitempty"`
	Value any     `json:"value,omitempty"`
}

func (n ArraySetItem) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"index": objects.NewValue(n.Index),
		"value": objects.NewValue(n.Value),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	index, err := requireNonNegativeIntegerInput(input, "index")
	if err != nil {
		return nil, err
	}
	if index >= array.Len() {
		return nil, fmt.Errorf("array index %d is out of range", index)
	}
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	result := validation.ArrayToSlice(array)
	result[index] = objects.ValueTo[any](value)
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayDeleteItem 返回去掉 index 位置后的新数组。
// ArrayDeleteItem returns a new array without the item at index.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。没有对应项时结果等于原来的 array。小数向 0 取整。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. When no item sits at that index, the result equals the original array. A fractional index is truncated toward zero.
type ArrayDeleteItem struct {
	Array any     `json:"array,omitempty"`
	Index float64 `json:"index,omitempty"`
}

func (n ArrayDeleteItem) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"index": objects.NewValue(n.Index),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	indexValue, err := validation.InputOrZero[float64](input, "index")
	if err != nil {
		return nil, err
	}
	if math.IsNaN(indexValue) || math.IsInf(indexValue, 0) {
		return nil, fmt.Errorf("input %q must be a number", "index")
	}
	indexValue = math.Trunc(indexValue)
	if indexValue < 0 || indexValue > float64(math.MaxInt) {
		return map[string]*objects.Value{"result": input["array"]}, nil
	}
	index := int(indexValue)
	if index < 0 || index >= array.Len() {
		return map[string]*objects.Value{"result": input["array"]}, nil
	}
	result := validation.ArrayToSlice(array)
	result = append(result[:index], result[index+1:]...)
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayAppendItem 把除 array 以外的输入按字段名的字典序追加到 array 末尾。
// ArrayAppendItem appends every input except array to array, in field-name order.
//
// array 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 其余输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// The other input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 原数组不会被修改。追加的值可以是 null。没有要追加的输入时，结果等于 array。
// The original array is not mutated. An appended value may be null. With nothing to append, the result equals array.
type ArrayAppendItem struct {
	Array any `json:"array,omitempty"`
}

func (n ArrayAppendItem) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	keys := make([]string, 0, len(input))
	for key := range input {
		if key == "array" {
			continue
		}
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := validation.ArrayToSlice(array)
	for _, key := range keys {
		value, err := validation.RequireInput(input, key)
		if err != nil {
			return nil, err
		}
		result = append(result, objects.ValueTo[any](value))
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayConcat 按输入字段名的字典序拼接数组。
// ArrayConcat concatenates the input arrays in field-name order.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 不是数组的输入按空数组计算。字段名决定顺序。没有输入时得到空数组。
// An input that is not an array is treated as an empty array. Field names decide the order. No inputs produce an empty array.
type ArrayConcat struct{}

func (n ArrayConcat) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	result := []any{}
	for _, key := range keys {
		array, err := requireArrayInput(input, key)
		if err != nil {
			return nil, err
		}
		for index := 0; index < array.Len(); index++ {
			result = append(result, array.Index(index).Interface())
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayDifference 按输入字段名的字典序，保留第一个数组里没有出现在其余任何数组中的元素。
// ArrayDifference keeps elements of the first array, in field-name order, that appear in none of the other arrays.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 不是数组的输入按空数组计算。字段名决定主数组，第一个的顺序和重复项都保留。其余数组里出现过的值会整份去掉，不按次数相减。比较和值相等用同一套规则。只有一个数组时结果就是它。没有输入时得到空数组。
// An input that is not an array is treated as an empty array. Field names decide the source array. Order and duplicates from the first array are kept. A value that appears in any later array is removed entirely, not once per occurrence. Comparison uses the same rule as value equality. A single array is returned unchanged. No inputs produce an empty array.
type ArrayDifference struct{}

func (n ArrayDifference) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	array, others, err := arrayWithOthers(input)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(keepArrayItems(array, others, false))}, nil
}

// ArrayIntersection 按输入字段名的字典序，保留第一个数组里同时出现在其余每一个数组中的元素。
// ArrayIntersection keeps elements of the first array, in field-name order, that appear in every other array.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 不是数组的输入按空数组计算。字段名决定主数组，第一个的顺序和重复项都保留。比较和值相等用同一套规则。只有一个数组时结果就是它。没有输入时得到空数组。某一份其余数组为空时结果为空数组。
// An input that is not an array is treated as an empty array. Field names decide the source array. Order and duplicates from the first array are kept. Comparison uses the same rule as value equality. A single array is returned unchanged. No inputs produce an empty array. An empty array among the others produces an empty result.
type ArrayIntersection struct{}

func (n ArrayIntersection) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	array, others, err := arrayWithOthers(input)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(keepArrayItems(array, others, true))}, nil
}

func arrayWithOthers(input map[string]*objects.Value) (reflect.Value, []reflect.Value, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	if len(keys) == 0 {
		return reflect.ValueOf([]any{}), nil, nil
	}
	array, err := requireArrayInput(input, keys[0])
	if err != nil {
		return reflect.Value{}, nil, err
	}
	others := make([]reflect.Value, 0, len(keys)-1)
	for _, key := range keys[1:] {
		other, err := requireArrayInput(input, key)
		if err != nil {
			return reflect.Value{}, nil, err
		}
		others = append(others, other)
	}
	return array, others, nil
}

func keepArrayItems(array reflect.Value, others []reflect.Value, every bool) []any {
	result := []any{}
	for index := 0; index < array.Len(); index++ {
		item := array.Index(index).Interface()
		kept := true
		if every {
			for _, other := range others {
				if !arrayHasItem(other, item) {
					kept = false
					break
				}
			}
		} else {
			for _, other := range others {
				if arrayHasItem(other, item) {
					kept = false
					break
				}
			}
		}
		if kept {
			result = append(result, item)
		}
	}
	return result
}

func arrayHasItem(array reflect.Value, item any) bool {
	for index := 0; index < array.Len(); index++ {
		if validation.ValueEqual(item, array.Index(index).Interface()) {
			return true
		}
	}
	return false
}

// ArraySlice 返回下标区间 [start, end) 的新数组。
// ArraySlice returns a new array for the index interval [start, end).
//
// array 和 start 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array and start are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// end 是指针。字段为 nil 表示截到数组末尾，指向 0 表示下标 0。键不存在或显式 nil 都是没传，用字段；字段也是 nil 时截到末尾。start 的 0 是有效默认值，表示从第一项开始。小数向 0 取整，负数当 0。区间颠倒或越界时失败。
// end is a pointer. A nil field means through the last item, and a pointer to 0 means index 0. A missing key and an explicit nil both count as omitted and use the field. A nil field slices through the last item. A zero start is a real default and means the first item. A fractional bound is truncated toward zero, and a negative bound is treated as 0. An inverted or out-of-range interval fails.
type ArraySlice struct {
	Array any      `json:"array,omitempty"`
	Start float64  `json:"start,omitempty"`
	End   *float64 `json:"end,omitempty"`
}

func (n ArraySlice) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"start": objects.NewValue(n.Start),
		"end":   objects.NewValue(n.End),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	start, err := requireNonNegativeIntegerInput(input, "start")
	if err != nil {
		return nil, err
	}
	end := array.Len()
	if value, exists := input["end"]; exists && value != nil && !value.IsNil() {
		end, err = requireNonNegativeIntegerInput(input, "end")
		if err != nil {
			return nil, err
		}
	}
	if start > end || end > array.Len() {
		return nil, fmt.Errorf("array slice [%d:%d] is out of range", start, end)
	}
	result := validation.ArrayToSlice(array)[start:end:end]
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArraySplit 在 index 处切开，左边是 [0, index)，右边是剩余部分。
// ArraySplit splits at index. The left side is [0, index) and the right side is the rest.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// index 为 0 时左边是空数组。越界失败。小数向 0 取整，负数当 0。
// An index of 0 makes the left side empty. An index outside the array fails. A fractional index is truncated toward zero, and a negative index is treated as 0.
type ArraySplit struct {
	Array any     `json:"array,omitempty"`
	Index float64 `json:"index,omitempty"`
}

func (n ArraySplit) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"index": objects.NewValue(n.Index),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	index, err := requireNonNegativeIntegerInput(input, "index")
	if err != nil {
		return nil, err
	}
	if index > array.Len() {
		return nil, fmt.Errorf("array split index %d is out of range", index)
	}
	items := validation.ArrayToSlice(array)
	return map[string]*objects.Value{
		"left":  objects.NewValue(items[:index:index]),
		"right": objects.NewValue(items[index:]),
	}, nil
}

// ArrayReverse 返回元素顺序颠倒的新数组。
// ArrayReverse returns a new array with the items reversed.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 原数组不会被修改。
// The original array is not mutated.
type ArrayReverse struct {
	Array any `json:"array,omitempty"`
}

func (n ArrayReverse) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	result := make([]any, array.Len())
	for index := 0; index < array.Len(); index++ {
		result[array.Len()-1-index] = array.Index(index).Interface()
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayFilter 保留 predicate 图节点返回 true 的项。
// ArrayFilter keeps items for which the predicate graph node returns true.
//
// predicate 是必填 config，填子图节点的名字，不是输入。array 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// predicate is required config and names the child graph node. It is not an input. array is an input default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 子图看到的是当前项。子图失败时整个节点失败，不会跳过该项。空数组得到空结果或相应的布尔初值。
// The child graph sees the current item. If the child fails, the whole node fails; the item is not skipped. An empty array yields an empty result or the corresponding boolean identity.
type ArrayFilter struct {
	Predicate string `json:"predicate"`
	Array     any    `json:"array,omitempty"`
}

func (n ArrayFilter) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	if n.Predicate == "" {
		return nil, fmt.Errorf("array filter requires predicate node")
	}
	result := []any{}
	for index := 0; index < array.Len(); index++ {
		item := array.Index(index).Interface()
		matched, err := invokeArrayPredicate(ctx, n.Predicate, item, index)
		if err != nil {
			return nil, err
		}
		if matched {
			result = append(result, item)
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayFind 返回第一个让 predicate 图节点为 true 的项，同时给出 index 和 found。
// ArrayFind returns the first item for which the predicate graph node returns true, together with index and found.
//
// predicate 是必填 config，填子图节点的名字，不是输入。array 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// predicate is required config and names the child graph node. It is not an input. array is an input default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 子图看到的是当前项。子图失败时整个节点失败，不会跳过该项。空数组得到空结果或相应的布尔初值。
// The child graph sees the current item. If the child fails, the whole node fails; the item is not skipped. An empty array yields an empty result or the corresponding boolean identity.
type ArrayFind struct {
	Predicate string `json:"predicate"`
	Array     any    `json:"array,omitempty"`
}

func (n ArrayFind) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	if n.Predicate == "" {
		return nil, fmt.Errorf("array find requires predicate node")
	}
	for index := 0; index < array.Len(); index++ {
		item := array.Index(index).Interface()
		matched, err := invokeArrayPredicate(ctx, n.Predicate, item, index)
		if err != nil {
			return nil, err
		}
		if matched {
			return map[string]*objects.Value{
				"result": objects.NewValue(item),
				"index":  objects.NewValue(index),
				"found":  objects.NewValue(true),
			}, nil
		}
	}
	return map[string]*objects.Value{
		"result": objects.NewValue(nil),
		"index":  objects.NewValue(-1),
		"found":  objects.NewValue(false),
	}, nil
}

// ArrayMap 对每一项调用 mapper 指向的图节点，收集返回值。
// ArrayMap calls the graph node named by mapper for each item and collects the returned values.
//
// mapper 是必填 config，填子图节点的名字，不是输入。array 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// mapper is required config and names the child graph node. It is not an input. array is an input default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 子图看到的是当前项。子图失败时整个节点失败，不会跳过该项。空数组得到空结果或相应的布尔初值。
// The child graph sees the current item. If the child fails, the whole node fails; the item is not skipped. An empty array yields an empty result or the corresponding boolean identity.
type ArrayMap struct {
	Mapper string `json:"mapper"`
	Array  any    `json:"array,omitempty"`
}

func (n ArrayMap) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	if n.Mapper == "" {
		return nil, fmt.Errorf("array map requires mapper node")
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	result := make([]any, array.Len())
	for index := 0; index < array.Len(); index++ {
		output, err := sp.Invoke(ctx, n.Mapper, map[string]*objects.Value{
			"item":  objects.NewValue(array.Index(index).Interface()),
			"index": objects.NewValue(index),
		})
		if err != nil {
			return nil, err
		}
		value, err := validation.RequireInput(output, "result")
		if err != nil {
			return nil, err
		}
		result[index] = objects.ValueTo[any](value)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArraySome 只要有一项让 predicate 图节点返回 true，结果就是 true。
// ArraySome returns true when any item makes the predicate graph node return true.
//
// predicate 是必填 config，填子图节点的名字，不是输入。array 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// predicate is required config and names the child graph node. It is not an input. array is an input default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 子图看到的是当前项。子图失败时整个节点失败，不会跳过该项。空数组得到空结果或相应的布尔初值。
// The child graph sees the current item. If the child fails, the whole node fails; the item is not skipped. An empty array yields an empty result or the corresponding boolean identity.
type ArraySome struct {
	Predicate string `json:"predicate"`
	Array     any    `json:"array,omitempty"`
}

func (n ArraySome) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	if n.Predicate == "" {
		return nil, fmt.Errorf("array some requires predicate node")
	}
	for index := 0; index < array.Len(); index++ {
		matched, err := invokeArrayPredicate(ctx, n.Predicate, array.Index(index).Interface(), index)
		if err != nil {
			return nil, err
		}
		if matched {
			return map[string]*objects.Value{"result": objects.NewValue(true)}, nil
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(false)}, nil
}

// ArrayEvery 每一项都让 predicate 图节点返回 true 时，结果才是 true。
// ArrayEvery returns true only when every item makes the predicate graph node return true.
//
// predicate 是必填 config，填子图节点的名字，不是输入。array 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// predicate is required config and names the child graph node. It is not an input. array is an input default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 子图看到的是当前项。子图失败时整个节点失败，不会跳过该项。空数组得到空结果或相应的布尔初值。
// The child graph sees the current item. If the child fails, the whole node fails; the item is not skipped. An empty array yields an empty result or the corresponding boolean identity.
type ArrayEvery struct {
	Predicate string `json:"predicate"`
	Array     any    `json:"array,omitempty"`
}

func (n ArrayEvery) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	if n.Predicate == "" {
		return nil, fmt.Errorf("array every requires predicate node")
	}
	for index := 0; index < array.Len(); index++ {
		matched, err := invokeArrayPredicate(ctx, n.Predicate, array.Index(index).Interface(), index)
		if err != nil {
			return nil, err
		}
		if !matched {
			return map[string]*objects.Value{"result": objects.NewValue(false)}, nil
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(true)}, nil
}

// ArrayReduce 从 initial 开始，用 reducer 指向的图节点逐项归约，最后写入 result。
// ArrayReduce starts from initial and reduces item by item with the graph node named by reducer. The final value is result.
//
// reducer 是必填 config，不是输入。array 和 initial 是输入默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// reducer is required config, not an input. array and initial are input defaults. are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组直接返回 initial。子图失败时整个节点失败。
// An empty array returns initial. If the child graph fails, the whole node fails.
type ArrayReduce struct {
	Reducer string `json:"reducer"`
	Array   any    `json:"array,omitempty"`
	Initial any    `json:"initial,omitempty"`
}

func (n ArrayReduce) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array":   objects.NewValue(n.Array),
		"initial": objects.NewValue(n.Initial),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	state, err := validation.RequireInput(input, "initial")
	if err != nil {
		return nil, err
	}
	if n.Reducer == "" {
		return nil, fmt.Errorf("array reduce requires reducer node")
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	for index := 0; index < array.Len(); index++ {
		output, err := sp.Invoke(ctx, n.Reducer, map[string]*objects.Value{
			"state": state,
			"item":  objects.NewValue(array.Index(index).Interface()),
			"index": objects.NewValue(index),
		})
		if err != nil {
			return nil, err
		}
		state, err = validation.RequireInput(output, "result")
		if err != nil {
			return nil, err
		}
	}
	return map[string]*objects.Value{"result": state}, nil
}

func invokeArrayPredicate(ctx context.Context, predicate string, item any, index int) (bool, error) {
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return false, fmt.Errorf("node requires workflow runtime context")
	}
	output, err := sp.Invoke(ctx, predicate, map[string]*objects.Value{
		"item":  objects.NewValue(item),
		"index": objects.NewValue(index),
	})
	if err != nil {
		return false, err
	}
	return validation.RequireInputType[bool](output, "result", "bool")
}

// ArraySomeWhere 判断是否至少有一项满足 where。
// ArraySomeWhere reports whether at least one item matches where.
//
// array 和 where 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array and where are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 条件不合法时失败，而不是返回 false。
// An invalid condition fails instead of returning false.
type ArraySomeWhere struct {
	Array any `json:"array,omitempty"`
	Where any `json:"where,omitempty"`
}

func (n ArraySomeWhere) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"where": objects.NewValue(n.Where),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	where, err := requireObjectInput(input, "where")
	if err != nil {
		return nil, err
	}
	conditions := objectToMap(where)
	for index := 0; index < array.Len(); index++ {
		matched, err := validation.MatchArrayItemWhere(array.Index(index).Interface(), conditions)
		if err != nil {
			return nil, fmt.Errorf("where: %w", err)
		}
		if matched {
			return map[string]*objects.Value{"result": objects.NewValue(true)}, nil
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(false)}, nil
}

// ArrayEveryWhere 判断是否每一项都满足 where。空数组得到 true。
// ArrayEveryWhere reports whether every item matches where. An empty array returns true.
//
// array 和 where 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array and where are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 条件不合法时失败，而不是返回 false。
// An invalid condition fails instead of returning false.
type ArrayEveryWhere struct {
	Array any `json:"array,omitempty"`
	Where any `json:"where,omitempty"`
}

func (n ArrayEveryWhere) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"where": objects.NewValue(n.Where),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	where, err := requireObjectInput(input, "where")
	if err != nil {
		return nil, err
	}
	conditions := objectToMap(where)
	for index := 0; index < array.Len(); index++ {
		matched, err := validation.MatchArrayItemWhere(array.Index(index).Interface(), conditions)
		if err != nil {
			return nil, fmt.Errorf("where: %w", err)
		}
		if !matched {
			return map[string]*objects.Value{"result": objects.NewValue(false)}, nil
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(true)}, nil
}

// ArrayFilterWhere 保留满足 where 的项，顺序不变。
// ArrayFilterWhere keeps the items that match where, in their original order.
//
// array 和 where 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array and where are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 条件不合法时失败，而不是返回 false。
// An invalid condition fails instead of returning false.
type ArrayFilterWhere struct {
	Array any `json:"array,omitempty"`
	Where any `json:"where,omitempty"`
}

func (n ArrayFilterWhere) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"where": objects.NewValue(n.Where),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	where, err := requireObjectInput(input, "where")
	if err != nil {
		return nil, err
	}
	conditions := objectToMap(where)
	result := []any{}
	for index := 0; index < array.Len(); index++ {
		item := array.Index(index).Interface()
		matched, err := validation.MatchArrayItemWhere(item, conditions)
		if err != nil {
			return nil, fmt.Errorf("where: %w", err)
		}
		if matched {
			result = append(result, item)
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ArrayFindWhere 返回第一个满足 where 的项，同时给出 index 和 found。
// ArrayFindWhere returns the first item that matches where, together with index and found.
//
// array 和 where 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// array and where are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 条件不合法时失败，而不是返回 false。
// An invalid condition fails instead of returning false.
type ArrayFindWhere struct {
	Array any `json:"array,omitempty"`
	Where any `json:"where,omitempty"`
}

func (n ArrayFindWhere) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"array": objects.NewValue(n.Array),
		"where": objects.NewValue(n.Where),
	})
	array, err := requireArrayInput(input, "array")
	if err != nil {
		return nil, err
	}
	where, err := requireObjectInput(input, "where")
	if err != nil {
		return nil, err
	}
	conditions := objectToMap(where)
	for index := 0; index < array.Len(); index++ {
		item := array.Index(index).Interface()
		matched, err := validation.MatchArrayItemWhere(item, conditions)
		if err != nil {
			return nil, fmt.Errorf("where: %w", err)
		}
		if matched {
			return map[string]*objects.Value{
				"result": objects.NewValue(item),
				"index":  objects.NewValue(index),
				"found":  objects.NewValue(true),
			}, nil
		}
	}
	return map[string]*objects.Value{
		"result": objects.NewValue(nil),
		"index":  objects.NewValue(-1),
		"found":  objects.NewValue(false),
	}, nil
}
