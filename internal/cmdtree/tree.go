// Package cmdtree 让一次启动的进程和它拉起的子进程可以一起被杀掉。
// Unix 用进程组。Windows 用 Job Object。
//
// Package cmdtree makes one started process and the processes it starts killable together.
// Unix uses a process group. Windows uses a job object.
package cmdtree

import (
	"context"
	"os"
	"os/exec"
)

// Tree 绑定到一个还没 Start 的 cmd。New 设置 cmd.Cancel。Adopt 在 Start 成功之后立刻调用。Release 在 Wait 之后调用，Start 失败时也要调用，它不杀进程。
// Tree is bound to a cmd that has not been started. New sets cmd.Cancel. Adopt runs immediately after a successful Start. Release runs after Wait, and also when Start fails. It does not kill the process.
type Tree struct {
	cmd     *exec.Cmd
	kill    func() error
	adopt   func() error
	release func()
}

func New(cmd *exec.Cmd) (*Tree, error) {
	t := &Tree{cmd: cmd}
	if err := attach(t); err != nil {
		return nil, err
	}
	cmd.Cancel = t.Kill
	return t, nil
}

func (t *Tree) Adopt() error {
	if t.adopt == nil {
		return nil
	}
	return t.adopt()
}

func (t *Tree) Kill() error {
	if t.kill == nil {
		return os.ErrProcessDone
	}
	return t.kill()
}

// KillWhenDone 在 ctx 结束且这次启动还没收尾时杀掉进程组。
// 主进程先退出后，CommandContext 不会再调用 Kill。还在本组里的进程靠这里补上。
// KillWhenDone kills the process group if ctx ends before done is closed.
// After the leader has already exited, CommandContext does not call Kill again. Processes still in the group are killed here.
func (t *Tree) KillWhenDone(ctx context.Context, done <-chan struct{}) {
	if ctx == nil || ctx.Done() == nil {
		return
	}
	select {
	case <-ctx.Done():
		select {
		case <-done:
		default:
			_ = t.Kill()
		}
	case <-done:
	}
}

func (t *Tree) Release() {
	if t.release == nil {
		return
	}
	release := t.release
	t.release = nil
	release()
}
