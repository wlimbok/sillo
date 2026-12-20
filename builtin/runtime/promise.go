package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// GetPromise 返回当前 frame 中名为 name 的 Promise 的 id、status、result 和 error。
// GetPromise returns the id, status, result, and error of the Promise named name in the current frame.
//
// name 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。 空白 name 会失败。
// name are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank name fails.
//
// Promise 不存在时失败。它只读取状态，不会等待 Promise 完成。要等待应使用路由上的 await。
// A missing Promise fails. This node only reads the state; it does not wait for the Promise to finish. Waiting belongs on a route await.
type GetPromise struct {
	Name string `json:"name,omitempty"`
}

func (node GetPromise) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"name": objects.NewValue(node.Name),
	})
	name, err := validation.RequireNonBlankStringInput(input, "name")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("promise %q requires workflow runtime context", name)
	}
	states, exists := sp.GetPromises([]string{name})
	promise := states[0]
	if !exists[0] {
		return nil, fmt.Errorf("promise %q does not exist in current frame", name)
	}
	return map[string]*objects.Value{
		"id":     objects.NewValue(promise.Id),
		"status": objects.NewValue(promise.Status),
		"result": objects.NewValue(promise.Result),
		"error":  objects.NewValue(promise.Error),
	}, nil
}

// GetPromises 按名字顺序返回当前 frame 中这些 Promise 的 id、status、result 和 error。
// GetPromises returns the id, status, result, and error of these Promises in the current frame, in name order.
//
// names 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。空列表返回空结果。某一项是空白名字会失败。
// names are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. An empty list returns an empty result. A blank name fails.
//
// 某个名字在当前 frame 里没有对应 Promise 时失败。它只读取状态，不会等待 Promise 完成，也不判断 wait，也不发信。要等待应使用路由上的 await。
// A name with no Promise in the current frame fails. This node only reads the state. It does not wait for a Promise to finish, does not decide wait, and does not send mail. Waiting belongs on a route await.
type GetPromises struct {
	Names []string `json:"names,omitempty"`
}

func (node GetPromises) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"names": objects.NewValue(node.Names),
	})
	names, err := validation.InputOrZero[[]string](input, "names")
	if err != nil {
		return nil, err
	}
	for index, name := range names {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("input %q item %d requires a non-blank name", "names", index)
		}
	}
	if len(names) == 0 {
		return map[string]*objects.Value{"result": objects.NewValue([]map[string]any{})}, nil
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("GetPromises requires workflow runtime context")
	}
	states, exists := sp.GetPromises(names)
	items := make([]map[string]any, len(names))
	for index, name := range names {
		if !exists[index] {
			return nil, fmt.Errorf("promise %q does not exist in current frame", name)
		}
		promise := states[index]
		items[index] = map[string]any{
			"id":     promise.Id,
			"status": promise.Status,
			"result": promise.Result,
			"error":  promise.Error,
		}
	}
	return map[string]*objects.Value{"result": objects.NewValue(items)}, nil
}
