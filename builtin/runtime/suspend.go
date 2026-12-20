package runtime

import (
	"context"
	"fmt"
	"maps"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

// Suspend 用当前全部输入作为挂起消息暂停任务。恢复执行时，输出是 resume 传入的值。
// Suspend pauses the task and uses every current input as the suspend message. When execution resumes, the output is the value supplied to resume.
//
// 输入是开放字段，没有 config。调用方看到的挂起消息就是这些字段。
// The inputs are open and there is no config. The suspend message the caller sees is exactly these fields.
//
// 必须在运行时里执行。恢复值的形状由调用方和后续节点约定，这个节点本身不检查。
// It must run inside the runtime. The shape of the resume value is a contract between the caller and the following nodes. This node does not check it.
type Suspend struct{}

func (Suspend) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	sp := graph.GetSpirit(ctx)
	if sp == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if resume := sp.ResumeValue(); resume != nil {
		return maps.Clone(resume), nil
	}
	sp.Suspend(maps.Clone(input))
	return nil, nil
}
