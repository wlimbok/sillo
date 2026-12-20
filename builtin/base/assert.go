package base

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// Assert 在 condition 为 false 时让节点失败。condition 为 true 时成功且没有输出。
// Assert fails the node when condition is false. A true condition succeeds and produces no output.
//
// condition 和 message 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// condition and message are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// false 会触发失败，它是有效的条件值。合并之后 message 仍然是空字符串时，错误文本用 assert failed。
// false does fail the node. It is a real condition value. When the merged message is still empty, the error text is assert failed.
type Assert struct {
	Message   string `json:"message"`
	Condition bool   `json:"condition,omitempty"`
}

func (n Assert) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"condition": objects.NewValue(n.Condition),
		"message":   objects.NewValue(n.Message),
	})
	condition, err := validation.InputOrZero[bool](input, "condition")
	if err != nil {
		return nil, err
	}
	if condition {
		return nil, nil
	}
	message := n.Message
	if _, exists := input["message"]; exists {
		message, err = validation.InputOrZero[string](input, "message")
		if err != nil {
			return nil, err
		}
	}
	if message == "" {
		message = "assert failed"
	}
	return nil, fmt.Errorf("assert err: %s", message)
}
