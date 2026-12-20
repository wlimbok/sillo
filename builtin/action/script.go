package action

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/internal/local"
	"github.com/wlimbok/sillo/internal/objects"
)

// Script 用本机 python3 或 node 执行一段 python 或 javascript。
// Script runs a python program with the local python3, or a javascript program with the local node.
//
// language、source 和 dir 只写在节点上，不是输入，也不能由连线覆盖。空白 language 或 source 会失败。language 只能是 python 或 javascript。
// language, source, and dir are written on the node. They are not inputs, and a wire cannot override them. A blank language or source fails. language must be python or javascript.
//
// 全部输入编码成一个 JSON object 写入 stdin，字段名保持不变。没有输入时 stdin 是 {}。名叫 dir 的输入也写进 stdin，不作为启动目录。
// Every input is encoded as one JSON object on stdin, keeping the field names. No inputs means stdin is {}. An input named dir is written to stdin and is not the start directory.
//
// dir 是启动目录。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// stdout 必须只含一个 JSON object，它的字段就是节点输出。日志写到 stderr，不进入输出。非零退出、非法输出、解释器缺失和启动失败都返回 error。
// stdout must contain one JSON object, and its fields are the node output. Logs go to stderr and are not outputs. A non-zero exit, illegal output, a missing interpreter, and a failed start all return an error.
//
// 调用方启动的是这个解释器进程。取消和 timeout 使用 task context。这个进程结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和脚本 source；恢复后重新执行，不恢复解释器进程或脚本写下的文件。脚本以当前用户权限运行，不是 sandbox。
// The caller starts this interpreter process. Cancel and timeout use the task context. When this process exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and the script source. Resume runs the node again and does not restore an interpreter process or files the script created. The program runs as the current user. This is not a sandbox.
type Script struct {
	Language string `json:"language"`
	Source   string `json:"source"`
	Dir      string `json:"dir,omitempty"`
}

func (n Script) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	language := strings.TrimSpace(n.Language)
	if language == "" {
		return nil, fmt.Errorf("config %q is required", "language")
	}
	if strings.TrimSpace(n.Source) == "" {
		return nil, fmt.Errorf("config %q is required", "source")
	}
	if input == nil {
		input = map[string]*objects.Value{}
	}
	dir, err := commandDir(n.Dir)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	stdout, err := local.Script(ctx, language, n.Source, dir, raw)
	if err != nil {
		return nil, err
	}
	return decodeScriptOutput(stdout)
}

func decodeScriptOutput(stdout []byte) (map[string]*objects.Value, error) {
	var raw map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &raw); err != nil {
		return nil, fmt.Errorf("script output must be a JSON object: %w", err)
	}
	if raw == nil {
		return nil, fmt.Errorf("script output must be a JSON object")
	}
	output := make(map[string]*objects.Value, len(raw))
	for key, value := range raw {
		output[key] = objects.NewValue(value)
	}
	return output, nil
}
