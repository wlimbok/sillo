package base

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"sort"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// ObjectFrom 把全部输入字段组成一个对象，字段名就是输入名，写入 result。
// ObjectFrom builds one object from every input. Field names are the input names, and the object is written to result.
//
// 输入字段名由连线决定，是开放输入，不能收成固定的结构体字段，因此没有 config 默认值。
// Input names come from the wires. They are open inputs, cannot be fixed struct fields, and therefore have no config defaults.
//
// 输入里的 null 也会成为对象字段。没有输入时得到空对象。
// A null input still becomes an object field. No inputs produce an empty object.
type ObjectFrom struct{}

func (n ObjectFrom) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if _, err := validation.RequireInput(input, key); err != nil {
			return nil, err
		}
		result[key] = objects.ValueTo[any](value)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectExpand 把 object 的每个字段展开成同名输出。
// ObjectExpand expands every field of object into an output of the same name.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type ObjectExpand struct {
	Object any `json:"object,omitempty"`
}

func (n ObjectExpand) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	objectMap := objectToMap(object)
	result := make(map[string]*objects.Value, len(objectMap))
	for key, value := range objectMap {
		if output, ok := value.(*objects.Value); ok {
			result[key] = output
		} else {
			result[key] = objects.NewValue(value)
		}
	}
	return result, nil
}

// ObjectGetField 读取 object 中已经存在的 key，写入 result。
// ObjectGetField reads the existing key from object into result.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 字段不存在时失败，不会返回 null。
// A missing field fails instead of returning null.
type ObjectGetField struct {
	Object any    `json:"object,omitempty"`
	Key    string `json:"key,omitempty"`
}

func (n ObjectGetField) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"key":    objects.NewValue(n.Key),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	key, err := validation.RequireInputType[string](input, "key", "string")
	if err != nil {
		return nil, err
	}
	value, exists := validation.ObjectField(object, key)
	if !exists {
		return nil, fmt.Errorf("object field %q does not exist", key)
	}
	if output, ok := value.Interface().(*objects.Value); ok {
		return map[string]*objects.Value{"result": output}, nil
	}
	return map[string]*objects.Value{"result": objects.NewValue(value.Interface())}, nil
}

// ObjectSetField 返回一份新对象，其中 key 被设为 value，其他字段保留。
// ObjectSetField returns a new object with key set to value and the other fields kept.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 不会修改输入对象本身。key 为空字符串也会写成字段。
// It does not mutate the input object. An empty key is still written as a field.
type ObjectSetField struct {
	Object any    `json:"object,omitempty"`
	Key    string `json:"key,omitempty"`
	Value  any    `json:"value,omitempty"`
}

func (n ObjectSetField) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"key":    objects.NewValue(n.Key),
		"value":  objects.NewValue(n.Value),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	key, err := validation.InputOrZero[string](input, "key")
	if err != nil {
		return nil, err
	}
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	result, err := setObjectField(object, key, objects.ValueTo[any](value))
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectDeleteField 返回去掉 key 之后的新对象。
// ObjectDeleteField returns a new object without key.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// key 本来就不存在时，结果与原对象相同，不算失败。
// When key is already absent, the result matches the original object and is not a failure.
type ObjectDeleteField struct {
	Object any    `json:"object,omitempty"`
	Key    string `json:"key,omitempty"`
}

func (n ObjectDeleteField) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"key":    objects.NewValue(n.Key),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	key, err := validation.InputOrZero[string](input, "key")
	if err != nil {
		return nil, err
	}
	result, err := deleteObjectField(object, key)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectGetKeys 按名称排序返回对象的键。
// ObjectGetKeys returns the object keys sorted by name.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 顺序是稳定的字典序，方便后续按同一顺序取数组。
// The order is stable lexicographic order, which keeps later array access aligned.
type ObjectGetKeys struct {
	Object any `json:"object,omitempty"`
}

func (n ObjectGetKeys) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	keys := sortedObjectKeys(objectToMap(object))
	return map[string]*objects.Value{"result": objects.NewValue(keys)}, nil
}

// ObjectGetValues 按键名排序返回对象的值。
// ObjectGetValues returns object values ordered by sorted key name.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 值和键按同一键名排序对齐。
// Values follow the same key-name order as the keys.
type ObjectGetValues struct {
	Object any `json:"object,omitempty"`
}

func (n ObjectGetValues) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	objectMap := objectToMap(object)
	keys := sortedObjectKeys(objectMap)
	values := make([]any, len(keys))
	for index, key := range keys {
		values[index] = objectMap[key]
	}
	return map[string]*objects.Value{"result": objects.NewValue(values)}, nil
}

// ObjectPickFields 返回只包含 keys 指定的顶层字段的新对象。
// ObjectPickFields returns a new object containing only the top-level fields named by keys.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 不存在的键不会出现，也不会补 null。
// Missing keys are omitted and are not filled with null.
type ObjectPickFields struct {
	Object any `json:"object,omitempty"`
	Keys   any `json:"keys,omitempty"`
}

func (n ObjectPickFields) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"keys":   objects.NewValue(n.Keys),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	keys, err := validation.InputOrZero[[]string](input, "keys")
	if err != nil {
		return nil, err
	}
	result := map[string]any{}
	for _, key := range keys {
		value, exists := validation.ObjectField(object, key)
		if exists {
			result[key] = value.Interface()
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectHasField 判断 object 是否含有顶层字段 key。
// ObjectHasField reports whether object contains the top-level field key.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 只看顶层，不看嵌套路径。
// It looks only at the top level, not at a nested path.
type ObjectHasField struct {
	Object any    `json:"object,omitempty"`
	Key    string `json:"key,omitempty"`
}

func (n ObjectHasField) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"key":    objects.NewValue(n.Key),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	key, err := validation.InputOrZero[string](input, "key")
	if err != nil {
		return nil, err
	}
	_, exists := validation.ObjectField(object, key)
	return map[string]*objects.Value{"result": objects.NewValue(exists)}, nil
}

func sortedObjectKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// ObjectEntries 按键名排序返回键值条目。
// ObjectEntries returns key-value entries sorted by key name.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 每项同时带上键和值。
// Each item carries both the key and the value.
type ObjectEntries struct {
	Object any `json:"object,omitempty"`
}

func (n ObjectEntries) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	objectMap := objectToMap(object)
	keys := sortedObjectKeys(objectMap)
	result := make([]any, len(keys))
	for index, key := range keys {
		result[index] = map[string]any{"key": key, "value": objectMap[key]}
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectFromEntries 用 entries 重新组成对象。
// ObjectFromEntries rebuilds an object from entries.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 重复键以后出现的为准。
// A repeated key keeps the later entry.
type ObjectFromEntries struct {
	Entries any `json:"entries,omitempty"`
}

func (n ObjectFromEntries) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"entries": objects.NewValue(n.Entries),
	})
	entries, err := requireArrayInput(input, "entries")
	if err != nil {
		return nil, err
	}
	result := map[string]any{}
	for index := 0; index < entries.Len(); index++ {
		key, value, err := objectEntry(entries.Index(index).Interface())
		if err != nil {
			return nil, fmt.Errorf("entry %d: %w", index, err)
		}
		result[key] = value
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectSetFields 把 fields 里的字段覆盖到 object 上，返回新对象。
// ObjectSetFields overlays the fields of fields onto object and returns a new object.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 只覆盖 fields 里出现的键，其余键保留。
// Only keys present in fields are replaced.
type ObjectSetFields struct {
	Object any `json:"object,omitempty"`
	Fields any `json:"fields,omitempty"`
}

func (n ObjectSetFields) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"fields": objects.NewValue(n.Fields),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	fields, err := requireObjectInput(input, "fields")
	if err != nil {
		return nil, err
	}
	result := objectToMap(object)
	maps.Copy(result, objectToMap(fields))
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectDeleteFields 返回去掉 keys 列出的顶层字段后的新对象。
// ObjectDeleteFields returns a new object without the top-level fields named by keys.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// keys 里多写的名字会被忽略。
// Names in keys that are not present are ignored.
type ObjectDeleteFields struct {
	Object any `json:"object,omitempty"`
	Keys   any `json:"keys,omitempty"`
}

func (n ObjectDeleteFields) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(n.Object),
		"keys":   objects.NewValue(n.Keys),
	})
	object, err := requireObjectInput(input, "object")
	if err != nil {
		return nil, err
	}
	keys, err := validation.InputOrZero[[]string](input, "keys")
	if err != nil {
		return nil, err
	}
	result := objectToMap(object)
	for _, key := range keys {
		delete(result, key)
	}
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

// ObjectMerge 浅合并 left 和 right，同名字段以 right 为准。
// ObjectMerge shallow-merges left and right. Same-named fields keep the right value.
//
// 这些输入字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// The input fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 嵌套对象不会递归合并。需要深合并时要先取出内层再合并。
// Nested objects are not merged recursively. Merge an inner object separately when a deep merge is required.
type ObjectMerge struct {
	Left  any `json:"left,omitempty"`
	Right any `json:"right,omitempty"`
}

func (n ObjectMerge) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"left":  objects.NewValue(n.Left),
		"right": objects.NewValue(n.Right),
	})
	left, err := requireObjectInput(input, "left")
	if err != nil {
		return nil, err
	}
	right, err := requireObjectInput(input, "right")
	if err != nil {
		return nil, err
	}
	result := objectToMap(left)
	maps.Copy(result, objectToMap(right))
	return map[string]*objects.Value{"result": objects.NewValue(result)}, nil
}

func objectEntry(entry any) (string, any, error) {
	value := validation.DereferenceValue(entry)
	if !value.IsValid() {
		return "", nil, fmt.Errorf("entry must be an object or pair array")
	}
	if validation.IsObjectValue(value) {
		keyValue, exists := validation.ObjectField(value, "key")
		if !exists {
			return "", nil, fmt.Errorf("object entry missing key")
		}
		key, ok := validation.StringValue(keyValue.Interface())
		if !ok {
			return "", nil, fmt.Errorf("object entry key must be a string")
		}
		fieldValue, exists := validation.ObjectField(value, "value")
		if !exists {
			return "", nil, fmt.Errorf("object entry missing value")
		}
		return key, fieldValue.Interface(), nil
	}
	if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
		return "", nil, fmt.Errorf("entry must be an object or pair array")
	}
	if value.Len() != 2 {
		return "", nil, fmt.Errorf("pair array entry must have length 2")
	}
	key, ok := validation.StringValue(value.Index(0).Interface())
	if !ok {
		return "", nil, fmt.Errorf("pair array entry key must be a string")
	}
	return key, value.Index(1).Interface(), nil
}

func setObjectField(object reflect.Value, key string, value any) (any, error) {
	result := objectToMap(object)
	result[key] = value
	return result, nil
}

func deleteObjectField(object reflect.Value, key string) (any, error) {
	result := objectToMap(object)
	delete(result, key)
	return result, nil
}

func objectToMap(object reflect.Value) map[string]any {
	switch object.Kind() {
	case reflect.Map:
		result := make(map[string]any, object.Len())
		for _, key := range object.MapKeys() {
			result[key.String()] = object.MapIndex(key).Interface()
		}
		return result
	case reflect.Struct:
		fields := validation.StructObjectFields(object.Type())
		result := make(map[string]any, len(fields))
		for _, field := range fields {
			result[field.Name] = object.Field(field.Index).Interface()
		}
		return result
	default:
		return map[string]any{}
	}
}
