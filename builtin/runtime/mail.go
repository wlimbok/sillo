package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// PostMail 把 mails 投进 runId 指定的 runtime 里、frameId 指定的正在运行的 frame。runId 为空时表示当前 runtime。
// PostMail delivers mails to the running frame identified by frameId in the runtime identified by runId. An empty runId means the current runtime.
//
// runId、frameId 和 mails 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。空白 frameId 会失败。
// runId, frameId, and mails are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A blank frameId fails.
//
// mails 必须是 graph.Mail 数组，每一项都要有非空 type。目标 runtime 已释放，或目标 frame 不存在、不是 running 时失败。
// mails must be an array of graph.Mail, and every item needs a non-empty type. It fails when the target runtime has been released, or the target frame does not exist or is not running.
type PostMail struct {
	RunId   string `json:"runId,omitempty"`
	FrameId string `json:"frameId,omitempty"`
	Mails   any    `json:"mails,omitempty"`
}

func (node PostMail) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"runId":   objects.NewValue(node.RunId),
		"frameId": objects.NewValue(node.FrameId),
		"mails":   objects.NewValue(node.Mails),
	})
	runId, err := validation.InputOrZero[string](input, "runId")
	if err != nil {
		return nil, err
	}
	frameId, err := validation.RequireNonBlankStringInput(input, "frameId")
	if err != nil {
		return nil, err
	}
	mails, err := validation.InputOrZero[[]graph.Mail](input, "mails")
	if err != nil {
		return nil, err
	}
	for index := range mails {
		if strings.TrimSpace(mails[index].Type) == "" {
			return nil, fmt.Errorf("input %q item %d requires non-empty type", "mails", index)
		}
		if mails[index].Body == nil {
			mails[index].Body = map[string]*objects.Value{}
		}
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if err := sp.PostMail(runId, frameId, mails...); err != nil {
		return nil, err
	}
	return nil, nil
}

// TakeMails 从当前 frame 的 mailbox 取走 types 里的全部信。
// TakeMails takes every mail of the given types from the current frame mailbox.
//
// types 和 wait 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。types 至少要有一个非空 type。
// types and wait are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. types needs at least one non-empty type.
//
// wait 为 false 且没有这些信时，输出空的 mails。wait 为 true 且没有这些信时，当前 task 进入 idle，这个节点不产生输出。
// With wait false and no such mail, the output mails are empty. With wait true and no such mail, the current task becomes idle and this node produces no output.
type TakeMails struct {
	Types []string `json:"types,omitempty"`
	Wait  bool     `json:"wait,omitempty"`
}

func (node TakeMails) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"types": objects.NewValue(node.Types),
		"wait":  objects.NewValue(node.Wait),
	})
	types, err := validation.RequireInputType[[]string](input, "types", "[]string")
	if err != nil {
		return nil, err
	}
	for index, typ := range types {
		if strings.TrimSpace(typ) == "" {
			return nil, fmt.Errorf("input %q item %d requires non-empty type", "types", index)
		}
	}
	if len(types) == 0 {
		return nil, fmt.Errorf("input %q requires a type", "types")
	}
	wait, err := validation.InputOrZero[bool](input, "wait")
	if err != nil {
		return nil, err
	}
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	return map[string]*objects.Value{
		"mails": objects.NewValue(sp.TakeMails(types, wait)),
	}, nil
}
