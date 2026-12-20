package runtime

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// EmitEvent 发出一个名为 name 的运行时事件，可选地带上 data。
// EmitEvent emits a runtime event named name, optionally with data.
//
// name 和 data 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 name 会失败。
// name and data are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank name fails.
//
// data 没传或不是对象时，事件照样发出，数据是空对象。
// Omitted data, or data that is not an object, still emits the event with an empty object.
type EmitEvent struct {
	Name string `json:"name,omitempty"`
	Data any    `json:"data,omitempty"`
}

func (node EmitEvent) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"name": objects.NewValue(node.Name),
		"data": objects.NewValue(node.Data),
	})
	name, err := validation.RequireNonBlankStringInput(input, "name")
	if err != nil {
		return nil, err
	}
	data := map[string]*objects.Value{}
	if value, exists := input["data"]; exists && value != nil && !value.IsNil() {
		data, err = valueMapFromValue(value)
		if err != nil {
			data = map[string]*objects.Value{}
		}
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	sp.EmitEvent(name, data)
	return nil, nil
}

// ListEventHistory 返回这个节点读取之前已经发出的运行时事件。
// ListEventHistory returns the runtime events emitted before this node reads the history.
//
// 没有输入，也没有 config。必须在运行时里执行。
// It has no inputs and no config. It must run inside the runtime.
//
// 不包含这次读取之后才发出的事件。
// It does not include events emitted after this read.
type ListEventHistory struct{}

func (ListEventHistory) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	events := sp.ListEventHistory()
	result := make([]map[string]any, len(events))
	for index, event := range events {
		data := event.Data
		if data == nil {
			data = map[string]*objects.Value{}
		}
		meta := event.Meta
		if meta == nil {
			meta = map[string]*objects.Value{}
		}
		result[index] = map[string]any{
			"name": event.Name,
			"data": data,
			"meta": meta,
		}
	}
	return map[string]*objects.Value{"events": objects.NewValue(result)}, nil
}

func valueMapFromValue(value *objects.Value) (map[string]*objects.Value, error) {
	return valueMapFromAny(objects.ValueTo[any](value))
}

func valueMapFromAny(value any) (map[string]*objects.Value, error) {
	if value == nil {
		return map[string]*objects.Value{}, nil
	}
	if wrapped, ok := value.(*objects.Value); ok {
		return valueMapFromValue(wrapped)
	}
	if typed, ok := value.(map[string]*objects.Value); ok {
		result := make(map[string]*objects.Value, len(typed))
		for key, item := range typed {
			result[key] = item
		}
		return result, nil
	}
	plain, err := objects.RequireValue[map[string]any](objects.NewValue(value))
	if err != nil {
		return nil, err
	}
	result := make(map[string]*objects.Value, len(plain))
	for key, item := range plain {
		result[key] = objects.NewValue(item)
	}
	return result, nil
}
