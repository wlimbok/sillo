package runtime

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// SetFrameName 设置当前 frame 的名称；name 可通过 config 或 input 提供，input 优先。空字符串清除名称。
// SetFrameName sets the current frame name. Name can come from config or input, with input taking precedence. An empty string clears the name.
//
// 名称在同一 Run 的所有 frame 中唯一；再次执行可以修改当前 frame 的名称。必须在 runtime 中执行。
// Names are unique across every frame in one Run. Repeated execution can update the current frame name. It must run inside the runtime.
type SetFrameName struct {
	Name string `json:"name,omitempty"`
}

func (node SetFrameName) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"name": objects.NewValue(node.Name),
	})
	name, err := validation.InputOrZero[string](input, "name")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.SetFrameName(name); err != nil {
		return nil, err
	}
	return nil, nil
}

// SetFrameDes 设置当前 frame 的说明；des 可通过 config 或 input 提供，input 优先。空字符串清除说明。
// SetFrameDes sets the current frame description. Des can come from config or input, with input taking precedence. An empty string clears the description.
//
// 说明不要求唯一。主 frame 不能设置。必须在 runtime 中执行。
// Descriptions are not unique. The main frame cannot be set. It must run inside the runtime.
type SetFrameDes struct {
	Des string `json:"des,omitempty"`
}

func (node SetFrameDes) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"des": objects.NewValue(node.Des),
	})
	des, err := validation.InputOrZero[string](input, "des")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.SetFrameDes(des); err != nil {
		return nil, err
	}
	return nil, nil
}

// SetFrameMark 设置当前 frame 的标记；mark 可通过 config 或 input 提供，input 优先。空字符串清除标记。
// SetFrameMark sets the current frame mark. Mark can come from config or input, with input taking precedence. An empty string clears the mark.
//
// 标记不要求唯一，也不是名称，不占用说明。主 frame 不能设置。必须在 runtime 中执行。
// Marks are not unique. A mark is not the name and does not use the description. The main frame cannot be set. It must run inside the runtime.
type SetFrameMark struct {
	Mark string `json:"mark,omitempty"`
}

func (node SetFrameMark) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"mark": objects.NewValue(node.Mark),
	})
	mark, err := validation.InputOrZero[string](input, "mark")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.SetFrameMark(mark); err != nil {
		return nil, err
	}
	return nil, nil
}
