package ai

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// ToolResultsCollector 读取图工具 Promise 的输出，收成一条 role 为 tool 的消息。
// ToolResultsCollector reads the outputs of graph-tool Promises and collects them into one role=tool message.
//
// messages 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// messages are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 失败的 Promise 收成一条文本 part，内容是它的 error，节点本身不因此失败。Promise 不存在，或还没进入终态，节点失败。
// A failed Promise becomes one text part whose content is its error, and that does not fail the node. A missing Promise, or one that is not terminal, fails the node.
//
// 可配合 ToolRouter 使用。
// Can be used with ToolRouter.
type ToolResultsCollector struct {
	Parts []spec.Part `json:"parts,omitempty"`
}

func (node ToolResultsCollector) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		partsKey: objects.NewValue(node.Parts),
	})
	callParts, err := validation.RequireInputType[[]spec.Part](input, partsKey, "[]spec.Part")
	if err != nil {
		return nil, fmt.Errorf("ToolResultsCollector err: %w", err)
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("ToolResultsCollector err: runtime not initialized")
	}
	names := make([]string, len(callParts))
	for i, callPart := range callParts {
		if callPart.Type != spec.ToolCallMessage {
			return nil, fmt.Errorf("ToolResultsCollector err: part must be a tool call")
		}
		names[i] = "toolCall:" + callPart.ToolCall.Id
	}
	states, exists := sp.GetPromises(names)
	parts := make([]spec.Part, 0, len(callParts))
	for i, callPart := range callParts {
		call := callPart.ToolCall
		if !exists[i] {
			return nil, fmt.Errorf("ToolResultsCollector err: promise %q does not exist", names[i])
		}
		promise := states[i]
		if promise.Status == graph.PromiseFailed {
			parts = append(parts, spec.Part{Type: spec.TextMessage, Content: promise.Error, ToolCall: call})
			continue
		}
		if promise.Status != graph.PromiseCompleted {
			return nil, fmt.Errorf("ToolResultsCollector err: promise %q is %s", names[i], promise.Status)
		}
		got, err := promiseResultParts(promise.Result, call)
		if err != nil {
			return nil, fmt.Errorf("ToolResultsCollector err: promise %q result: %w", names[i], err)
		}
		parts = append(parts, got...)
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(parts)}, nil
}

func promiseResultParts(result map[string]*objects.Value, call spec.ToolCall) ([]spec.Part, error) {
	value := result[partsKey]
	if value == nil || value.IsNil() {
		return nil, fmt.Errorf("missing %q", partsKey)
	}
	got, err := validation.RequireValueType[[]spec.Part]("promise parts", value, "[]spec.Part")
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, fmt.Errorf("empty parts")
	}
	for i := range got {
		if got[i].Type == "" {
			got[i].Type = spec.TextMessage
		}
		if got[i].ToolCall.Id == "" {
			got[i].ToolCall = call
		}
	}
	return got, nil
}
