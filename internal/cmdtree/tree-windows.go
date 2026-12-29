//go:build windows

package cmdtree

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"syscall"
)

func attach(t *Tree) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	t.cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
	t.adopt = func() error {
		// os/exec 要等 CreateProcess 返回才能拿到进程。这之前拉起的子进程不在 Job 里，Kill 杀不到。
		// os/exec only exposes the process after CreateProcess returns. A child started before that is outside the job, and Kill does not reach it.
		if t.cmd.Process == nil || t.cmd.Process.Pid <= 0 {
			return os.ErrProcessDone
		}
		handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(t.cmd.Process.Pid))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(handle)
		return windows.AssignProcessToJobObject(job, handle)
	}
	t.kill = func() error {
		jobErr := windows.TerminateJobObject(job, 1)
		var procErr error
		if t.cmd.Process == nil {
			procErr = os.ErrProcessDone
		} else {
			procErr = t.cmd.Process.Kill()
		}
		if jobErr == nil || procErr == nil {
			return nil
		}
		if errors.Is(procErr, os.ErrProcessDone) {
			return os.ErrProcessDone
		}
		return jobErr
	}
	t.release = func() {
		_ = windows.CloseHandle(job)
	}
	return nil
}
