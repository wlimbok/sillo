//go:build unix

package cmdtree

import (
	"errors"
	"os"
	"syscall"
)

func attach(t *Tree) error {
	t.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	t.adopt = func() error {
		if t.cmd.Process == nil || t.cmd.Process.Pid <= 1 {
			return os.ErrProcessDone
		}
		return nil
	}
	t.kill = func() error {
		pid := 0
		if t.cmd.Process != nil {
			pid = t.cmd.Process.Pid
		}
		return killProcessGroup(pid)
	}
	return nil
}

// 启动时这个进程自己一组。结束或取消时杀掉这一组。已经离开本组的进程不在这里。
// The process is placed in its own group at start. Exit or cancel kills that group. A process that left the group is not killed here.
func killProcessGroup(pid int) error {
	if pid <= 1 {
		return os.ErrProcessDone
	}
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		pgid = pid
	} else if pgid != pid {
		return os.ErrProcessDone
	}
	err = syscall.Kill(-pgid, syscall.SIGKILL)
	if errors.Is(err, syscall.ESRCH) {
		return os.ErrProcessDone
	}
	return err
}
