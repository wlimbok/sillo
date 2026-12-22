package runtime

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// GetRuntimeInfo 返回当前逻辑操作、frame 快照和节点身份，输出 opId、frameInfo 和 nodeName。
// GetRuntimeInfo returns the current logical operation, frame snapshot, and node identity as opId, frameInfo, and nodeName.
//
// 没有输入，也没有 config。它只能在图运行时里执行，单独调用会失败。
// It has no inputs and no config. It can run only inside the graph runtime, and a direct call fails.
//
// 这些身份在同一次运行中稳定，不要拿它们当业务主键。
// These identities are stable for one run. Do not use them as business primary keys.
type GetRuntimeInfo struct{}

func (GetRuntimeInfo) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	frame := sp.FrameInfo()
	return map[string]*objects.Value{
		"opId": objects.NewValue(sp.OpId()),
		"frameInfo": objects.NewValue(map[string]any{
			"id":       frame.Id,
			"name":     frame.Name,
			"des":      frame.Des,
			"mark":     frame.Mark,
			"parentId": frame.ParentId,
			"dock":     frame.Dock,
			"path":     frame.Path,
			"status":   frame.Status,
			"async":    frame.Async,
			"error":    frame.Error,
		}),
		"nodeName": objects.NewValue(sp.NodeName()),
	}, nil
}

// ListFrames 按创建顺序返回 runId 指定的 runtime 里的 frame。runId 为空时表示当前 runtime。
// ListFrames returns frames of the runtime identified by runId, in creation order. An empty runId means the current runtime.
//
// runId 是 config 默认值。输入没有这个字段时用字段值，空字符串表示当前 runtime。必须在运行时里执行。
// runId is the config default. An omitted input uses that field. An empty string means the current runtime. It must run inside the runtime.
//
// 快照是读取那一刻的状态，不会随后续变化自动更新。指定的 runtime 已经释放时失败。
// A snapshot is the state at the moment of the read. It does not update itself as later changes happen. A runtime that has already been released fails.
type ListFrames struct {
	RunId string `json:"runId,omitempty"`
}

func (node ListFrames) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"runId": objects.NewValue(node.RunId),
	})
	runId, err := validation.InputOrZero[string](input, "runId")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	frames, err := sp.Frames(runId)
	if err != nil {
		return nil, err
	}
	result := make([]map[string]any, len(frames))
	for index, frame := range frames {
		path := append([]int{}, frame.Path...)
		result[index] = map[string]any{
			"id":       frame.Id,
			"name":     frame.Name,
			"des":      frame.Des,
			"mark":     frame.Mark,
			"parentId": frame.ParentId,
			"dock":     frame.Dock,
			"path":     path,
			"status":   frame.Status,
			"async":    frame.Async,
			"error":    frame.Error,
		}
	}
	return map[string]*objects.Value{"frames": objects.NewValue(result)}, nil
}
