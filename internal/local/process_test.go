package local

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunReturnsWhenBackgroundProcessHoldsPipes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	started := time.Now()
	stdout, _, code, err := Run(ctx, "echo started; sleep 30 &", t.TempDir())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if code != 0 || !bytes.Contains(stdout, []byte("started")) {
		t.Fatalf("code=%d stdout=%q", code, stdout)
	}
	if time.Since(started) >= 8*time.Second {
		t.Fatal("run waited for the background sleep")
	}
}

func TestRunCancelKillsBackgroundChild(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, _, _, err := Run(ctx, "sleep 30 & echo $! > pid; wait", dir)
		errCh <- err
	}()
	pid := waitForPID(t, dir)
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("cancel stayed blocked on the pipe")
	}
	waitUntilGone(t, pid)
}

func TestRunCancelKillsBackgroundChildAfterLeaderExits(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, _, _, err := Run(ctx, "sleep 30 & echo $! > pid", dir)
		errCh <- err
	}()
	pid := waitForPID(t, dir)
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("cancel stayed blocked after the leader exited")
	}
	waitUntilGone(t, pid)
}

func TestScriptCancelKillsChild(t *testing.T) {
	dir := t.TempDir()
	source := "" +
		"import subprocess, time\n" +
		"child = subprocess.Popen(['sleep', '30'])\n" +
		"open('pid', 'w').write(str(child.pid))\n" +
		"time.sleep(60)\n"
	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		_, err := Script(ctx, "python", source, dir, nil)
		errCh <- err
	}()
	pid := waitForPID(t, dir)
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel: %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("script cancel stayed blocked")
	}
	waitUntilGone(t, pid)
}

func waitForPID(t *testing.T, dir string) int {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(dir + "/pid")
		if err == nil {
			n, convErr := strconv.Atoi(strings.TrimSpace(string(body)))
			if convErr == nil && n > 1 {
				return n
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("background pid was not written")
	return 0
}

func waitUntilGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("child %d still running", pid)
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func TestScriptReturnsWhenBackgroundChildHoldsPipes(t *testing.T) {
	dir := t.TempDir()
	source := "" +
		"import json, subprocess, sys\n" +
		"child = subprocess.Popen(['sleep', '30'])\n" +
		"open('pid', 'w').write(str(child.pid))\n" +
		"json.dump({'ok': True}, sys.stdout)\n"
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	started := time.Now()
	out, err := Script(ctx, "python", source, dir, nil)
	if err != nil {
		t.Fatalf("script: %v", err)
	}
	if !bytes.Contains(out, []byte(`"ok"`)) {
		t.Fatalf("stdout: %s", out)
	}
	if time.Since(started) >= 8*time.Second {
		t.Fatal("script waited for the background child")
	}
	pid := waitForPID(t, dir)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	waitUntilGone(t, pid)
}

func TestRunKillsChildWhenLeaderExits(t *testing.T) {
	dir := t.TempDir()
	started := time.Now()
	_, _, code, err := Run(context.Background(), "sleep 30 >/dev/null 2>&1 & echo $! > pid", dir)
	if err != nil || code != 0 {
		t.Fatalf("err=%v code=%d", err, code)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("run blocked on the escaped child")
	}
	pid := waitForPID(t, dir)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	waitUntilGone(t, pid)
}

func TestCommandEmitsLastLineWithoutNewline(t *testing.T) {
	var lines []string
	stdout, _, code, err := Command(context.Background(), []string{"bash", "-c", "printf 'one\ntwo'"}, t.TempDir(), func(line string) {
		lines = append(lines, line)
	})
	if err != nil || code != 0 {
		t.Fatalf("err=%v code=%d", err, code)
	}
	if stdout != "one\ntwo" {
		t.Fatalf("stdout=%q", stdout)
	}
	if strings.Join(lines, ",") != "one,two" {
		t.Fatalf("lines=%q", lines)
	}
}
