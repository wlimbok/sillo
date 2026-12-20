package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// GetOneShared 从当前 run 的共享状态读取一个 key，返回 exists 和 value。
// GetOneShared reads one key from the current run's shared state and returns exists and value.
//
// key 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 key 在合并后失败。
// key are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank key fails after merging.
//
// key 不存在时 exists 为 false，value 为 null，不算失败。必须在运行时里执行。
// A missing key returns exists false and a null value. That is not a failure. It must run inside the runtime.
type GetOneShared struct {
	Key string `json:"key,omitempty"`
}

func (node GetOneShared) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"key": objects.NewValue(node.Key),
	})
	key, err := validation.RequireNonBlankStringInput(input, "key")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	values := sp.GetShared([]string{key})
	value := values[0]
	if value == nil {
		return map[string]*objects.Value{
			"exists": objects.NewValue(false),
			"value":  objects.NewValue(nil),
		}, nil
	}
	return map[string]*objects.Value{
		"exists": objects.NewValue(true),
		"value":  objects.NewValue(objects.ValueTo[any](value)),
	}, nil
}

// SetShared 把 value 写入当前 run 共享状态的 key。
// SetShared writes value to key in the current run's shared state.
//
// key 和 value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 key 会失败。
// key and value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank key fails.
//
// value 没传时写入的是 null。必须在运行时里执行。
// An omitted value writes null. It must run inside the runtime.
type SetShared struct {
	Key   string `json:"key,omitempty"`
	Value any    `json:"value,omitempty"`
}

func (node SetShared) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"key":   objects.NewValue(node.Key),
		"value": objects.NewValue(node.Value),
	})
	key, err := validation.RequireNonBlankStringInput(input, "key")
	if err != nil {
		return nil, err
	}
	value, err := validation.RequireInput(input, "value")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.SetShared(key, value); err != nil {
		return nil, err
	}
	return nil, nil
}

// DeleteShared 从当前 run 的 shared 去掉这些 key。
// DeleteShared removes these keys from the current run's shared state.
//
// keys 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖。类型检查和业务检查都针对合并后的值。空列表什么都不删。
// keys is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, including an explicit zero. Type checks and business checks use the merged value. An empty list removes nothing.
//
// 有的 key 删掉，没有的不管，空白 key 也不算失败。值为 null 的 key 也会被去掉。必须在运行时里执行。空列表不需要运行时。
// A key that exists is removed. A missing key is left alone, and a blank key is not a failure. A key whose value is null is removed too. It must run inside the runtime. An empty list does not need the runtime.
type DeleteShared struct {
	Keys []string `json:"keys,omitempty"`
}

func (node DeleteShared) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"keys": objects.NewValue(node.Keys),
	})
	keys, err := validation.InputOrZero[[]string](input, "keys")
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, nil
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.DeleteShared(keys); err != nil {
		return nil, err
	}
	return nil, nil
}

// GetShared 按 key 顺序返回当前 run 的 shared，每一项是 exists 和 value。
// GetShared returns the current run's shared values in key order. Each item has exists and value.
//
// keys 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。空列表返回空结果。某一项是空白 key 会失败。
// keys are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An empty list returns an empty result. A blank key fails.
//
// key 不存在时 exists 为 false，value 为 null，不算失败。必须在运行时里执行。
// A missing key returns exists false and a null value. That is not a failure. It must run inside the runtime.
type GetShared struct {
	Keys []string `json:"keys,omitempty"`
}

func (node GetShared) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"keys": objects.NewValue(node.Keys),
	})
	keys, err := validation.InputOrZero[[]string](input, "keys")
	if err != nil {
		return nil, err
	}
	for index, key := range keys {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("input %q item %d requires a non-blank key", "keys", index)
		}
	}
	if len(keys) == 0 {
		return map[string]*objects.Value{"result": objects.NewValue([]map[string]any{})}, nil
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("GetShared requires workflow runtime context")
	}
	values := sp.GetShared(keys)
	items := make([]map[string]any, len(keys))
	for index, value := range values {
		var stored any
		if value != nil {
			stored = objects.ValueTo[any](value)
		}
		items[index] = map[string]any{
			"exists": value != nil,
			"value":  stored,
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(items)}, nil
}
