package action

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/local"
	"github.com/wlimbok/sillo/internal/objects"
)

// Bash 用本机 bash -c 执行一条命令，返回 stdout、stderr 和退出码。
// Bash runs one command with the local bash -c and returns stdout, stderr, and the exit code.
//
// command 是 config 默认值。输入没有这个字段时用字段值，空字符串也算已经给出；输入里出现这个字段就覆盖，显式空字符串也会覆盖。合并后仍然是空白就失败。
// command is a config default. An omitted input uses that field, and an empty string counts as given. An input that contains the field overrides it, including an explicit empty string. A merged value that is still blank fails.
//
// 输出 stdout、stderr 和 code。code 是退出码，0 表示成功，非零也是正常结果，不让节点失败。bash 缺失、启动失败和取消才返回 error。
// The outputs are stdout, stderr, and code. code is the exit code. 0 means success, and a non-zero code is still a normal result, not a node failure. A missing bash, a failed start, and cancellation return an error.
//
// dir 是启动目录，也是 config 默认值。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory and is also a config default. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// 调用方启动的是这个 bash。取消和 timeout 使用 task context。这个 bash 结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和 command；恢复后重新执行。命令以当前用户权限运行，不是 sandbox。Windows 上同样是 bash -c，PATH 里需要有 bash.exe。
// The caller starts this bash. Cancel and timeout use the task context. When this bash exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and command. Resume runs the node again. The command runs as the current user. This is not a sandbox. Windows runs the same bash -c and needs bash.exe on PATH.
type Bash struct {
	Command string `json:"command"`
	Dir     string `json:"dir,omitempty"`
}

func (node Bash) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"command": objects.NewValue(node.Command),
		"dir":     objects.NewValue(node.Dir),
	})
	command, err := validation.RequireNonBlankStringInput(input, "command")
	if err != nil {
		return nil, err
	}
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	dir, err = commandDir(dir)
	if err != nil {
		return nil, err
	}
	return runBash(ctx, command, dir)
}

func commandDir(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	var err error
	if dir == "" {
		dir, err = os.Getwd()
	} else {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("dir is not a directory")
	}
	return dir, nil
}

func runBash(ctx context.Context, command, dir string) (map[string]*objects.Value, error) {
	stdout, stderr, code, err := local.Run(ctx, command, dir)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"stdout": objects.NewValue(string(stdout)),
		"stderr": objects.NewValue(string(stderr)),
		"code":   objects.NewValue(code),
	}, nil
}
