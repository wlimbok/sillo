package base

import (
	"context"
	"slices"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// StringConcat 按输入字段名的字典序拼接字符串。
// StringConcat concatenates the input strings in field-name order.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 每个输入都必须是字符串。字段名决定顺序。空字符串是有效的一段，不会被跳过。没有输入时得到空字符串。
// Every input must be a string. Field names decide the order. An empty string is a real piece and is not skipped. No inputs produce an empty string.
type StringConcat struct{}

func (n StringConcat) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	var result strings.Builder
	for _, key := range keys {
		text, err := validation.InputOrZero[string](input, key)
		if err != nil {
			return nil, err
		}
		result.WriteString(text)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result.String())}, nil
}

// StringTrim 去掉 value 两端的 Unicode 空白。
// StringTrim removes leading and trailing Unicode whitespace from value.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 中间的空白会保留。
// Whitespace in the middle is kept.
type StringTrim struct {
	Value string `json:"value,omitempty"`
}

func (n StringTrim) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.InputOrZero[string](input, "value")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strings.TrimSpace(value))}, nil
}

// StringReplace 把 value 里出现的 old 全部换成 new。
// StringReplace replaces every old in value with new.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// old 为空时按字符串替换的规则处理，不会被当成没传。
// An empty old follows the string replacement rule and is not treated as omission.
type StringReplace struct {
	Value string `json:"value,omitempty"`
	Old   string `json:"old,omitempty"`
	New   string `json:"new,omitempty"`
}

func (n StringReplace) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
		"old":   objects.NewValue(n.Old),
		"new":   objects.NewValue(n.New),
	})
	value, err := validation.InputOrZero[string](input, "value")
	if err != nil {
		return nil, err
	}
	old, err := validation.InputOrZero[string](input, "old")
	if err != nil {
		return nil, err
	}
	newValue, err := validation.InputOrZero[string](input, "new")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strings.ReplaceAll(value, old, newValue))}, nil
}

// StringSplit 用 separator 拆分 value，结果是字符串数组。
// StringSplit splits value by separator into a string array.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空分隔符会按字符拆开，它是有效配置。
// An empty separator splits into characters. It is a real value.
type StringSplit struct {
	Value     string `json:"value,omitempty"`
	Separator string `json:"separator,omitempty"`
}

func (n StringSplit) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value":     objects.NewValue(n.Value),
		"separator": objects.NewValue(n.Separator),
	})
	value, err := validation.InputOrZero[string](input, "value")
	if err != nil {
		return nil, err
	}
	separator, err := validation.InputOrZero[string](input, "separator")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strings.Split(value, separator))}, nil
}

// StringJoin 用 separator 把 values 里的字符串连起来。
// StringJoin joins the strings in values with separator.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// values 不是字符串数组时当成空数组。某一项不是字符串时当成空字符串。空数组得到空字符串。
// A values value that is not an array of strings is treated as an empty array. An item that is not a string is treated as an empty string. An empty array produces an empty string.
type StringJoin struct {
	Values    any    `json:"values,omitempty"`
	Separator string `json:"separator,omitempty"`
}

func (n StringJoin) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"values":    objects.NewValue(n.Values),
		"separator": objects.NewValue(n.Separator),
	})
	raw, err := validation.RequireInput(input, "values")
	if err != nil {
		return nil, err
	}
	separator, sepErr := validation.InputOrZero[string](input, "separator")
	if sepErr != nil {
		return nil, sepErr
	}
	values, err := requireArrayValue(`input "values"`, raw)
	if err != nil {
		return map[string]*objects.Value{"result": objects.NewValue("")}, nil
	}
	stringsToJoin := make([]string, values.Len())
	for index := 0; index < values.Len(); index++ {
		text, ok := validation.StringValue(values.Index(index).Interface())
		if !ok {
			text = ""
		}
		stringsToJoin[index] = text
	}
	return map[string]*objects.Value{"result": objects.NewValue(strings.Join(stringsToJoin, separator))}, nil
}
