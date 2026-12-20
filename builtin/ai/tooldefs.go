package ai

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// ToolDefs 是资源节点。它交出一个 spec.ToolDefsGetter，输出 toolDefsKey。它不复制工具表，也不在 Load 时生成定义。
// ToolDefs is a resource node. It returns a spec.ToolDefsGetter and outputs toolDefsKey. It does not copy the tool table, and it does not build definitions in Load.
//
// Tools 不是 nil 时，Load 用它，不调用 Spare。否则用 Load 上下文里 spirit 的当前 slot 调用 Spare。得不到 spec.ToolsGetter 时 Load 返回错误。返回的 spec.ToolDefsGetter 每次调用都执行这个函数，再生成定义，Load 时不复制工具表，也不生成定义。函数返回 nil、空 map，或其中的工具是 nil，给出空定义或跳过该工具，这不是错误。定义名为空或和键不一致时用 map 的键。
// When Tools is not nil, Load uses it and does not call Spare. Otherwise Load calls Spare with the current slot from the spirit on its context. Load returns an error when it does not get a spec.ToolsGetter. Each call of the returned spec.ToolDefsGetter runs that function and builds definitions. Load does not copy the tool table and does not build definitions. A nil map, an empty map, or a nil tool in it yields an empty definition list or skips that tool, which is not an error. An empty definition name, or one that differs from the key, uses the map key.
type ToolDefs struct {
	Tools spec.ToolsGetter
	Spare func(slot map[string]any) spec.ToolsGetter
}

func (node ToolDefs) Load(ctx context.Context, _ map[string]*objects.Value) (any, string, error) {
	var fn spec.ToolsGetter
	if node.Tools != nil {
		fn = node.Tools
	} else if node.Spare != nil {
		sp := graph.GetSpirit(ctx)
		if sp != nil {
			fn = node.Spare(sp.GetSlot())
		}
	}
	if fn == nil {
		return nil, "", fmt.Errorf("resource ToolDefs: cannot load spec.ToolsGetter")
	}
	return spec.ToolDefsGetter(func() []spec.ToolDef {
		return spec.ToolDefs(fn())
	}), "toolDefsKey", nil
}
