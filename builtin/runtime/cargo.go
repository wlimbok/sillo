package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// GetCargo 从当前 frame 的 cargo 读取 key，返回 exists 和 value。
// GetCargo reads key from the current frame's cargo and returns exists and value.
//
// key 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 key 会失败。
// key are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank key fails.
//
// cargo 只在当前 frame 内可见，不会流到其他 frame。不存在的 key 返回 exists false。读取不发事件。
// Cargo is visible only inside the current frame and does not flow to other frames. A missing key returns exists false. A read emits no event.
type GetCargo struct {
	Key string `json:"key,omitempty"`
}

func (node GetCargo) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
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
	values := sp.GetCargos([]string{key})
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

// SetCargo 把 value 写入当前 frame cargo 的 key。
// SetCargo writes value to key in the current frame's cargo.
//
// key 和 value 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 key 会失败。
// key and value are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank key fails.
//
// 没传 value 时写入 null。其他 frame 读不到这份数据。写入会发出一条事件，数据是写完后的 values 和这次的 updates。frame 在事件 meta 的 `_frame` 里，不在 data 里。
// An omitted value writes null. Other frames cannot read this data. A write emits one event whose data is the values after the write and the updates from this write. The frame is event meta `_frame`, not a data field.
type SetCargo struct {
	Key   string `json:"key,omitempty"`
	Value any    `json:"value,omitempty"`
}

func (node SetCargo) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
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
	if err := sp.SetCargo(key, value); err != nil {
		return nil, err
	}
	return nil, nil
}

// GetCargos 按 key 顺序返回当前 frame 的 cargo，每一项是 exists 和 value。
// GetCargos returns the current frame's cargo in key order. Each item has exists and value.
//
// keys 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。空列表返回空结果。某一项是空白 key 会失败。
// keys are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An empty list returns an empty result. A blank key fails.
//
// cargo 只在当前 frame 内可见，不会流到其他 frame。不存在的 key 返回 exists false、value null，不算失败。必须在运行时里执行。
// Cargo is visible only inside the current frame and does not flow to other frames. A missing key returns exists false and a null value. That is not a failure. It must run inside the runtime.
type GetCargos struct {
	Keys []string `json:"keys,omitempty"`
}

func (node GetCargos) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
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
		return nil, fmt.Errorf("GetCargos requires workflow runtime context")
	}
	values := sp.GetCargos(keys)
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
