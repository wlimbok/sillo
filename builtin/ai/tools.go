package ai

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// Tools 是资源节点。它交出一个 spec.ToolGetter，输出 toolKey。它不从输入构造工具，也不复制工具表。
// Tools is a resource node. It returns a spec.ToolGetter and outputs toolKey. It does not build the tools from input, and it does not copy the tool table.
//
// Tools 不是 nil 时，Load 用它，不调用 Spare。否则用 Load 上下文里 spirit 的当前 slot 调用 Spare。得不到 spec.ToolsGetter 时 Load 返回错误。返回的 spec.ToolGetter 每次按名字查找都调用这个函数，不复制工具表。函数返回 nil、名字不存在或该位置的工具是 nil 时给出 nil，由 ToolCaller 写成 not found。空 map 表示没有工具。
// When Tools is not nil, Load uses it and does not call Spare. Otherwise Load calls Spare with the current slot from the spirit on its context. Load returns an error when it does not get a spec.ToolsGetter. Each lookup of the returned spec.ToolGetter calls that function, and the tool table is not copied. A nil map, an absent name, or a nil tool at that name yields nil, which ToolCaller reports as not found. An empty map means there are no tools.
type Tools struct {
	Tools spec.ToolsGetter
	Spare func(slot map[string]any) spec.ToolsGetter
}

func (node Tools) Load(ctx context.Context, _ map[string]*objects.Value) (any, string, error) {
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
		return nil, "", fmt.Errorf("resource Tools: cannot load spec.ToolsGetter")
	}
	return spec.ToolGetter(func(name string) spec.Tool {
		tools := fn()
		return tools[name]
	}), "toolKey", nil
}
