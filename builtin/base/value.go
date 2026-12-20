package base

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"sort"
	"strconv"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// Pass 原样返回全部输入，字段名和值都不改。
// Pass returns every input unchanged, including field names and values.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 它不做类型检查。
// It does not check types.
type Pass struct{}

func (n Pass) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return maps.Clone(input), nil
}

// InputPick 只保留 config keys 里列出的输入字段，并按 keys 的顺序写入输出。没列出的字段被丢掉。
// InputPick keeps only the input fields named by config keys and writes them in that order. Fields that are not listed are dropped.
//
// keys 是必填配置，不是输入，也不能省略。节点的其他输入是开放的，所以被挑选的字段名不能再做成默认值字段。
// keys is required config, not an input, and cannot be omitted. The other inputs are open, so the picked field names are not default fields.
//
// keys 里某个名字在输入中不存在时，输出里就不出现它，不会补 null。空 keys 会得到空输出。
// A listed name that is absent from the input is absent from the output; it is not filled with null. Empty keys produce an empty output.
type InputPick struct {
	Keys []string `json:"keys"`
}

func (n InputPick) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	output := make(map[string]*objects.Value, len(n.Keys))
	for _, key := range n.Keys {
		if value := input[key]; value != nil {
			output[key] = value
		}
	}
	return output, nil
}

// UUID 每次执行返回一个新的 UUID 字符串，输出字段是 value。没有输入，也没有 config。
// UUID returns a new UUID string in value on every execution. It has no inputs and no config.
//
// 同一个节点在同一次运行里执行多次会得到不同的值。不要把它当成稳定的节点 id。
// Executing the same node more than once in a run yields different values. Do not treat it as a stable node id.
type UUID struct{}

func (n UUID) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	return map[string]*objects.Value{"value": objects.NewValue(uuid.NewString())}, nil
}

// Const 返回配置好的 JSON 值，输出字段是 value。节点没有输入。
// Const returns the configured JSON value in the output field value. The node has no inputs.
//
// value 是必填 config。数字、字符串、布尔、null、对象和数组都可以，只要能编码成 JSON。
// value is required config. Numbers, strings, booleans, null, objects, and arrays are all valid when they encode as JSON.
//
// 运行中这个值不变。
// The value does not change during a run.
type Const struct {
	Value any `json:"value"`
}

func (c Const) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	value := objects.NewValue(c.Value)
	if _, err := value.MarshalJSON(); err != nil {
		return nil, fmt.Errorf("constant is not a valid JSON value: %w", err)
	}
	return map[string]*objects.Value{"value": value}, nil
}

// ValueOr 按输入字段名的字典序查找，返回第一个非 null 的值；全部为 null 或没有输入时，result 为 null。
// ValueOr scans inputs in field-name order and returns the first non-null value. result is null when every value is null or there is no input.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// null 会被跳过，0、false 和空字符串不会。字段名决定优先级，所以要用不会随序列化变化的名字。
// null is skipped. 0, false, and an empty string are not. Field names decide priority, so use names that do not change across serialization.
//
// 比较的是 JSON null，不是字段缺失。缺失的字段根本不会出现在输入里。
// The comparison is against JSON null, not a missing field. A missing field is not present in the input at all.
type ValueOr struct{}

func (n ValueOr) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := input[key]
		if value == nil || objects.ValueTo[any](value) == nil {
			continue
		}
		return map[string]*objects.Value{"result": value}, nil
	}
	return map[string]*objects.Value{"result": objects.NewValue(nil)}, nil
}

// ValueSwitch 把 condition 转成分支名，返回同名输入；没有这个分支时使用名为 _ 的输入。输出还有 matched 和 found。
// ValueSwitch turns condition into a branch name and returns the input of that name. It uses the input named _ when that branch is absent. It also outputs matched and found.
//
// condition 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// condition are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 其余字段是开放的分支输入，不能做成 config。condition 没传时按 null 处理，会落到 _。没有命中也没有 _ 时失败。
// The other fields are open branch inputs and cannot be config. An omitted condition is treated as null and falls through to _. It fails when nothing matches and _ is absent.
//
// 字符串原样作为分支名，数字会转成它的十进制文本，布尔值转成 true 或 false，null 对应 _。
// A string is the branch name as written. A number becomes its decimal text, a boolean becomes true or false, and null selects _.
type ValueSwitch struct {
	Condition any `json:"condition,omitempty"`
}

func (n ValueSwitch) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"condition": objects.NewValue(n.Condition),
	})
	condition, err := validation.RequireInput(input, "condition")
	if err != nil {
		return nil, err
	}
	key, err := valueSwitchKey(objects.ValueTo[any](condition))
	if err != nil {
		return nil, err
	}
	if key != "condition" && key != "_" {
		if value := input[key]; value != nil {
			return map[string]*objects.Value{
				"result":  value,
				"matched": objects.NewValue(key),
				"found":   objects.NewValue(true),
			}, nil
		}
	}
	if value := input["_"]; value != nil {
		return map[string]*objects.Value{
			"result":  value,
			"matched": objects.NewValue(""),
			"found":   objects.NewValue(false),
		}, nil
	}
	return nil, fmt.Errorf("switch case %q does not exist and default is missing", key)
}

func valueSwitchKey(value any) (string, error) {
	if value == nil {
		return "_", nil
	}
	if text, ok := validation.StringValue(value); ok {
		return text, nil
	}
	if number, ok := validation.NumberValue(value); ok {
		// 用十进制，不用科学计数法，才能对上分支字段名里写下的数字。
		// Decimal form, not scientific notation, so the key matches the digits written as the branch field name.
		return strconv.FormatFloat(number, 'f', -1, 64), nil
	}
	if boolean, ok := validation.BoolValue(value); ok {
		return fmt.Sprint(boolean), nil
	}
	typeName, ok := validation.TypeNameOf(value)
	if !ok {
		typeName = fmt.Sprintf("%T", value)
	}
	return "", fmt.Errorf("input %q must be a string, number, boolean, or null, got %s", "condition", typeName)
}

// ValueGetPath 从 value 里按 path 取值，写入 result。路径不存在时 result 为 null，不算失败。
// ValueGetPath reads path from value into result. A path that does not exist yields null and is not a failure.
//
// value 和 path 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value and path are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// path 使用点号和方括号表示对象字段与数组下标。value 不是对象或数组、或者 path 语法不合法时失败。
// path uses dots and brackets for object fields and array indexes. It fails when value is not an object or array, or when the path syntax is invalid.
type ValueGetPath struct {
	Value any    `json:"value,omitempty"`
	Path  string `json:"path,omitempty"`
}

func (n ValueGetPath) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
		"path":  objects.NewValue(n.Path),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	path, err := validation.RequireInputType[string](input, "path", "string")
	if err != nil {
		return nil, err
	}
	result, exists, err := validation.SelectValuePath(objects.ValueTo[any](value), path)
	if err != nil {
		return nil, fmt.Errorf("path: %w", err)
	}
	if !exists {
		result = nil
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ValueMatchesWhere 判断 value 是否同时满足 where 里的全部条件，结果是布尔值。
// ValueMatchesWhere reports whether value satisfies every condition in where. The result is a boolean.
//
// value 和 where 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value and where are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// where 的键是路径或根值比较。条件写错、或者 value 的形状对不上时失败，而不是返回 false。
// Keys in where are path or root comparisons. An invalid condition, or a value with the wrong shape, fails instead of returning false.
type ValueMatchesWhere struct {
	Value any `json:"value,omitempty"`
	Where any `json:"where,omitempty"`
}

func (n ValueMatchesWhere) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
		"where": objects.NewValue(n.Where),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	where, err := requireObjectInput(input, "where")
	if err != nil {
		return nil, err
	}
	matched, err := validation.MatchesValueWhere(objects.ValueTo[any](value), objectToMap(where))
	if err != nil {
		return nil, fmt.Errorf("where: %w", err)
	}
	return map[string]*objects.Value{"result": objects.NewValue(matched)}, nil
}

// TypeOf 返回 value 的 JSON 类型名：null、boolean、number、string、array 或 object。
// TypeOf returns the JSON type name of value: null, boolean, number, string, array, or object.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 没传 value 时默认值是 nil，类型名是 null。这和显式传入 null 的结果相同。不能表示的值会失败。
// An omitted value defaults to nil, whose type name is null. That is the same result as an explicit null. A value that cannot be represented fails.
type TypeOf struct {
	Value any `json:"value,omitempty"`
}

func (n TypeOf) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	result, ok := validation.TypeNameOf(objects.ValueTo[any](value))
	if !ok {
		return nil, fmt.Errorf("input %q is not a JSON value", "value")
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// RequireString 把 value 读成字符串并写入 result。
// RequireString reads value as a string and writes that string to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 只有 Go string 可以通过，结果是这段文本。[]byte、time.Time、数字、布尔、对象、数组和 null 失败。
// Only a Go string passes, and the result is that text. []byte, time.Time, a number, boolean, object, array, or null fails.
type RequireString struct {
	Value any `json:"value,omitempty"`
}

func (n RequireString) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	text, ok := validation.StringValue(objects.ValueTo[any](value))
	if !ok {
		return nil, fmt.Errorf("input %q must be of type string", "value")
	}
	return map[string]*objects.Value{"result": objects.NewValue(text)}, nil
}

// RequireNumber 确认 value 是数字，通过后原样写入 result。
// RequireNumber checks that value is a number and writes it unchanged to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 类型不符时失败，不会做隐式转换。null 会失败。
// A value of the wrong type fails. There is no implicit conversion. Null fails.
type RequireNumber struct {
	Value any `json:"value,omitempty"`
}

func (n RequireNumber) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[float64](input, "value", "number")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value)}, nil
}

// RequireBoolean 确认 value 是布尔值，通过后原样写入 result。
// RequireBoolean checks that value is a boolean and writes it unchanged to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 类型不符时失败，不会做隐式转换。null 会失败。
// A value of the wrong type fails. There is no implicit conversion. Null fails.
type RequireBoolean struct {
	Value any `json:"value,omitempty"`
}

func (n RequireBoolean) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[bool](input, "value", "boolean")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value)}, nil
}

// RequireObject 确认 value 是对象，通过后原样写入 result。
// RequireObject checks that value is an object and writes it unchanged to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 类型不符时失败，不会做隐式转换。null 会失败。
// A value of the wrong type fails. There is no implicit conversion. Null fails.
type RequireObject struct {
	Value any `json:"value,omitempty"`
}

func (n RequireObject) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	if _, err := requireObjectValue("input \"value\"", value); err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": value}, nil
}

// RequireArray 确认 value 是数组，通过后原样写入 result。
// RequireArray checks that value is an array and writes it unchanged to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 类型不符时失败，不会做隐式转换。null 会失败。
// A value of the wrong type fails. There is no implicit conversion. Null fails.
type RequireArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	if _, err := requireArrayValue("input \"value\"", value); err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": value}, nil
}

// RequireStringArray 确认 value 是数组，且每一项都是字符串，通过后原样返回。
// RequireStringArray checks that value is an array whose every item is strings, then returns it unchanged.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组可以通过。任何一项类型不符时失败，并指出下标。它不会丢掉不合项。
// An empty array passes. Any item of the wrong type fails, and the error names the index. It does not drop the bad item.
type RequireStringArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireStringArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	return requireArrayItems(input, "string", func(value any) bool {
		_, ok := validation.StringValue(value)
		return ok
	})
}

// RequireNumberArray 确认 value 是数组，且每一项都是数字，通过后原样返回。
// RequireNumberArray checks that value is an array whose every item is numbers, then returns it unchanged.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组可以通过。任何一项类型不符时失败，并指出下标。它不会丢掉不合项。
// An empty array passes. Any item of the wrong type fails, and the error names the index. It does not drop the bad item.
type RequireNumberArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireNumberArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	return requireArrayItems(input, "number", func(value any) bool {
		_, ok := validation.NumberValue(value)
		return ok
	})
}

// RequireBooleanArray 确认 value 是数组，且每一项都是布尔值，通过后原样返回。
// RequireBooleanArray checks that value is an array whose every item is booleans, then returns it unchanged.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组可以通过。任何一项类型不符时失败，并指出下标。它不会丢掉不合项。
// An empty array passes. Any item of the wrong type fails, and the error names the index. It does not drop the bad item.
type RequireBooleanArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireBooleanArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	return requireArrayItems(input, "boolean", func(value any) bool {
		_, ok := validation.BoolValue(value)
		return ok
	})
}

// RequireObjectArray 确认 value 是数组，且每一项都是对象，通过后原样返回。
// RequireObjectArray checks that value is an array whose every item is objects, then returns it unchanged.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组可以通过。任何一项类型不符时失败，并指出下标。它不会丢掉不合项。
// An empty array passes. Any item of the wrong type fails, and the error names the index. It does not drop the bad item.
type RequireObjectArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireObjectArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	return requireArrayItems(input, "object", func(value any) bool {
		return validation.IsObjectValue(validation.DereferenceValue(value))
	})
}

// RequireNullArray 确认 value 是数组，且每一项都是null，通过后原样返回。
// RequireNullArray checks that value is an array whose every item is nulls, then returns it unchanged.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空数组可以通过。任何一项类型不符时失败，并指出下标。它不会丢掉不合项。
// An empty array passes. Any item of the wrong type fails, and the error names the index. It does not drop the bad item.
type RequireNullArray struct {
	Value any `json:"value,omitempty"`
}

func (n RequireNullArray) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	return requireArrayItems(input, "null", func(value any) bool {
		typeName, ok := validation.TypeNameOf(value)
		return ok && typeName == "null"
	})
}

func requireArrayItems(input map[string]*objects.Value, typeName string, valid func(any) bool) (map[string]*objects.Value, error) {
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	array, err := requireArrayValue("input \"value\"", value)
	if err != nil {
		return nil, err
	}
	for index := 0; index < array.Len(); index++ {
		if !valid(array.Index(index).Interface()) {
			return nil, fmt.Errorf("input %q item %d must be of type %s", "value", index, typeName)
		}
	}
	return map[string]*objects.Value{"result": value}, nil
}

// RequireNull 确认 value 是null，通过后原样写入 result。
// RequireNull checks that value is null and writes it unchanged to result.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 类型不符时失败，不会做隐式转换。
// A value of the wrong type fails. There is no implicit conversion.
type RequireNull struct {
	Value any `json:"value,omitempty"`
}

func (n RequireNull) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	if typ, ok := validation.TypeNameOf(objects.ValueTo[any](value)); !ok || typ != "null" {
		return nil, fmt.Errorf("input %q must be of type null", "value")
	}
	return map[string]*objects.Value{"result": value}, nil
}

// Convert 按 config to 把 value 转成 string、number 或 bool。to 只能是这三个名字之一，它是转换目标，不是输入。
// Convert converts value to string, number, or bool according to config to. to must be one of those three names. It is the conversion target, not an input.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 转不成目标类型、或者数字结果不是有限值时失败。
// It fails when the value cannot be converted, or when a numeric result is not finite.
type Convert struct {
	To string `json:"to"`
}

func (n Convert) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	raw := objects.ValueTo[any](value)
	var result any
	switch n.To {
	case "string":
		if text, ok := validation.StringValue(raw); ok {
			result = text
		} else if number, ok := validation.NumberValue(raw); ok {
			result = strconv.FormatFloat(number, 'g', -1, 64)
		} else if boolean, ok := validation.BoolValue(raw); ok {
			result = strconv.FormatBool(boolean)
		} else {
			return nil, fmt.Errorf("input %q must be a string, number, or boolean", "value")
		}
	case "number":
		if number, ok := validation.NumberValue(raw); ok {
			result = number
		} else if text, ok := validation.StringValue(raw); ok {
			parsed, parseErr := strconv.ParseFloat(text, 64)
			if parseErr != nil {
				return nil, fmt.Errorf("convert input %q to number: %w", "value", parseErr)
			}
			if math.IsNaN(parsed) || math.IsInf(parsed, 0) {
				return nil, fmt.Errorf("convert input %q to number: result is not finite", "value")
			}
			result = parsed
		} else if boolean, ok := validation.BoolValue(raw); ok {
			if boolean {
				result = float64(1)
			} else {
				result = float64(0)
			}
		} else {
			return nil, fmt.Errorf("input %q must be a string, number, or boolean", "value")
		}
	case "bool":
		if boolean, ok := validation.BoolValue(raw); ok {
			result = boolean
		} else if text, ok := validation.StringValue(raw); ok {
			result, err = strconv.ParseBool(text)
			if err != nil {
				return nil, fmt.Errorf("convert input %q to bool: %w", "value", err)
			}
		} else if number, ok := validation.NumberValue(raw); ok {
			result = number != 0
		} else {
			return nil, fmt.Errorf("input %q must be a string, number, or boolean", "value")
		}
	default:
		return nil, fmt.Errorf("unsupported conversion target %q", n.To)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// StringFromNumber 把数字 value 格式化成字符串。
// StringFromNumber Formats numeric value as a string.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 非数字会失败。 需要多种目标类型共用一个节点时用 Convert。
// A non-number fails. Use Convert when several target types share one node.
type StringFromNumber struct {
	Value float64 `json:"value,omitempty"`
}

func (n StringFromNumber) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[float64](input, "value", "number")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strconv.FormatFloat(value, 'g', -1, 64))}, nil
}

// StringFromBoolean 把布尔 value 格式化成 true 或 false。
// StringFromBoolean Formats boolean value as true or false.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 非布尔值会失败。 需要多种目标类型共用一个节点时用 Convert。
// A non-boolean fails. Use Convert when several target types share one node.
type StringFromBoolean struct {
	Value bool `json:"value,omitempty"`
}

func (n StringFromBoolean) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[bool](input, "value", "boolean")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(strconv.FormatBool(value))}, nil
}

// NumberFromString 把字符串 value 解析成数字。
// NumberFromString Parses string value as a number.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 解析失败或结果不是有限数字时失败。 需要多种目标类型共用一个节点时用 Convert。
// It fails when parsing fails or the result is not finite. Use Convert when several target types share one node.
type NumberFromString struct {
	Value string `json:"value,omitempty"`
}

func (n NumberFromString) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[string](input, "value", "string")
	if err != nil {
		return nil, err
	}
	result, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil, fmt.Errorf("convert input %q to number: %w", "value", err)
	}
	if math.IsNaN(result) || math.IsInf(result, 0) {
		return nil, fmt.Errorf("convert input %q to number: result is not finite", "value")
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// NumberFromBoolean 把布尔 value 转成数字，true 是 1，false 是 0。
// NumberFromBoolean Converts boolean value to a number: true is 1 and false is 0.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 非布尔值会失败。 需要多种目标类型共用一个节点时用 Convert。
// A non-boolean fails. Use Convert when several target types share one node.
type NumberFromBoolean struct {
	Value bool `json:"value,omitempty"`
}

func (n NumberFromBoolean) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[bool](input, "value", "boolean")
	if err != nil {
		return nil, err
	}
	if value {
		return map[string]*objects.Value{"result": objects.NewValue(float64(1))}, nil
	}
	return map[string]*objects.Value{"result": objects.NewValue(float64(0))}, nil
}

// BooleanFromString 把字符串 value 解析成布尔值，接受 Go 的 ParseBool 形式。
// BooleanFromString Parses string value as a boolean, using Go's ParseBool forms.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 无法解析时失败。 需要多种目标类型共用一个节点时用 Convert。
// It fails when the text cannot be parsed. Use Convert when several target types share one node.
type BooleanFromString struct {
	Value string `json:"value,omitempty"`
}

func (n BooleanFromString) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[string](input, "value", "string")
	if err != nil {
		return nil, err
	}
	result, err := strconv.ParseBool(value)
	if err != nil {
		return nil, fmt.Errorf("convert input %q to boolean: %w", "value", err)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// BooleanFromNumber 把数字 value 转成布尔值，只有 0 是 false。
// BooleanFromNumber Converts numeric value to a boolean. Only 0 is false.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 非数字会失败。 需要多种目标类型共用一个节点时用 Convert。
// A non-number fails. Use Convert when several target types share one node.
type BooleanFromNumber struct {
	Value float64 `json:"value,omitempty"`
}

func (n BooleanFromNumber) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInputType[float64](input, "value", "number")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(value != 0)}, nil
}

// ParseJSON 把字符串 value 按 JSON 解析，结果可以是对象、数组、字符串、数字、布尔或 null。
// ParseJSON parses the string value as JSON. The result may be an object, array, string, number, boolean, or null.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// value 不是合法 JSON 时失败，错误会带上原始解析原因。它不会把普通文本包成字符串。
// It fails when value is not valid JSON, and the error includes the underlying parse reason. It does not wrap plain text as a string.
//
// 可配合 StringifyJSON 使用。
// Can be used with StringifyJSON.
type ParseJSON struct {
	Value string `json:"value,omitempty"`
}

func (n ParseJSON) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	text, err := validation.RequireInputType[string](input, "value", "string")
	if err != nil {
		return nil, err
	}
	var result any
	if err := json.Unmarshal([]byte(text), &result); err != nil {
		return nil, fmt.Errorf("parse input %q as JSON: %w", "value", err)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// StringifyJSON 把 value 编码成紧凑 JSON 字符串，对象键按编码结果的顺序输出。
// StringifyJSON encodes value as a compact JSON string. Object keys follow the encoding order.
//
// value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 没传 value 时得到的是 null 这个 JSON 文本，不是空字符串。不能编码成 JSON 的值会失败。
// An omitted value becomes the JSON text null, not an empty string. A value that cannot be encoded as JSON fails.
type StringifyJSON struct {
	Value any `json:"value,omitempty"`
}

func (n StringifyJSON) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"value": objects.NewValue(n.Value),
	})
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	data, err := value.MarshalJSON()
	if err != nil {
		return nil, fmt.Errorf("stringify input %q as JSON: %w", "value", err)
	}
	return map[string]*objects.Value{"result": objects.NewValue(string(data))}, nil
}
