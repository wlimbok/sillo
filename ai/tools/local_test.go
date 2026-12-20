package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/wlimbok/sillo/ai/spec"
)

func resultText(t *testing.T, result []spec.Part) string {
	t.Helper()
	if len(result) != 1 || result[0].Type != spec.TextMessage {
		t.Fatalf("result: %#v", result)
	}
	return result[0].Content
}

func TestReadFileReturnsImagePDFAndNotebook(t *testing.T) {
	root := t.TempDir()
	read := ReadFile{}
	image := filepath.Join(root, "dot.png")
	png := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if err := os.WriteFile(image, png, 0o644); err != nil {
		t.Fatal(err)
	}
	imageResult := read.Call(context.Background(), `{"file_path":"`+image+`"}`)
	if len(imageResult) != 1 || imageResult[0].Type != spec.ImageMessage || !strings.HasPrefix(imageResult[0].Content, "data:image/") {
		t.Fatalf("image: %#v", imageResult)
	}

	pdf := filepath.Join(root, "doc.pdf")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	missingPages := resultText(t, read.Call(context.Background(), `{"file_path":"`+pdf+`"}`))
	if !strings.Contains(missingPages, "pages") {
		t.Fatalf("pdf pages: %s", missingPages)
	}
	pdfResult := read.Call(context.Background(), `{"file_path":"`+pdf+`","pages":"1"}`)
	if len(pdfResult) != 1 || pdfResult[0].Type != spec.FileMessage || !strings.HasPrefix(pdfResult[0].Content, "data:application/pdf") {
		t.Fatalf("pdf: %#v", pdfResult)
	}

	notebook := filepath.Join(root, "demo.ipynb")
	body, err := json.Marshal(map[string]any{"cells": []map[string]any{{"cell_type": "code", "source": "print(1)"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notebook, body, 0o644); err != nil {
		t.Fatal(err)
	}
	got := resultText(t, read.Call(context.Background(), `{"file_path":"`+notebook+`"}`))
	if !strings.Contains(got, "cell 1 code") || !strings.Contains(got, "print(1)") {
		t.Fatalf("notebook: %s", got)
	}
}

func TestLocalBashStartsBackground(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := resultText(t, LocalBash{}.Call(ctx, `{"command":"sleep 30","run_in_background":true}`))
	pid := bashPID(t, started)
	cancel()
	time.Sleep(100 * time.Millisecond)
	if !processAlive(pid) {
		t.Fatal("caller cancel killed the background command")
	}
}

func TestLocalBashBackgroundTimeoutStopsIt(t *testing.T) {
	started := resultText(t, LocalBash{}.Call(context.Background(), `{"command":"sleep 30","run_in_background":true,"timeout":300}`))
	pid := bashPID(t, started)
	deadline := time.Now().Add(3 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatal("timeout did not stop the background command")
	}
}

func TestLocalBashBackgroundDrainsStderr(t *testing.T) {
	started := resultText(t, LocalBash{}.Call(context.Background(), `{"command":"dd if=/dev/zero bs=1024 count=128 of=/dev/stderr >/dev/null","run_in_background":true}`))
	pid := bashPID(t, started)
	deadline := time.Now().Add(3 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatal("background command did not exit after writing stderr")
	}
}

func bashPID(t *testing.T, started string) int {
	t.Helper()
	if !strings.HasPrefix(started, "started bash-") {
		t.Fatalf("background: %s", started)
	}
	pid, err := strconv.Atoi(strings.TrimPrefix(started, "started bash-"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		proc, err := os.FindProcess(pid)
		if err == nil {
			_ = proc.Kill()
		}
	})
	return pid
}

func TestReadFileAndWriteFile(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(root, "dir", "note.txt")
	write := WriteFile{}
	wrote := resultText(t, write.Call(context.Background(), `{"file_path":"`+note+`","content":"one\ntwo\nthree\n"}`))
	if strings.HasPrefix(wrote, "error:") {
		t.Fatalf("write: %s", wrote)
	}
	body, err := os.ReadFile(note)
	if err != nil || string(body) != "one\ntwo\nthree\n" {
		t.Fatalf("file = %q err=%v", body, err)
	}
	replaced := resultText(t, write.Call(context.Background(), `{"file_path":"`+note+`","content":"next\n"}`))
	if strings.HasPrefix(replaced, "error:") {
		t.Fatalf("replace: %s", replaced)
	}

	read := ReadFile{}
	if err := os.WriteFile(note, []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := resultText(t, read.Call(context.Background(), `{"file_path":"`+note+`","offset":2,"limit":1}`))
	if got != "     2\ttwo\n" {
		t.Fatalf("read: %q", got)
	}
	rest := resultText(t, read.Call(context.Background(), `{"file_path":"`+note+`","offset":2}`))
	if rest != "     2\ttwo\n" || strings.Contains(rest, "truncated") {
		t.Fatalf("read to end: %q", rest)
	}
	secret := filepath.Join(outside, "secret")
	open := resultText(t, read.Call(context.Background(), `{"file_path":"`+secret+`"}`))
	if !strings.Contains(open, "nope") || strings.Contains(open, "not allowed") {
		t.Fatalf("unrestricted: %s", open)
	}
	blank := resultText(t, ReadFile{Roots: []string{"  "}}.Call(context.Background(), `{"file_path":"`+secret+`"}`))
	if !strings.Contains(blank, "nope") || strings.Contains(blank, "not allowed") {
		t.Fatalf("blank root: %s", blank)
	}
	escaped := resultText(t, ReadFile{Roots: []string{root}}.Call(context.Background(), `{"file_path":"`+secret+`"}`))
	if !strings.Contains(escaped, "not allowed") || strings.Contains(escaped, "nope") {
		t.Fatalf("escape: %s", escaped)
	}
	second := t.TempDir()
	other := filepath.Join(second, "other.txt")
	if err := os.WriteFile(other, []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resultText(t, ReadFile{Roots: []string{root, second}}.Call(context.Background(), `{"file_path":"`+other+`"}`)); !strings.Contains(got, "other") {
		t.Fatalf("second root: %s", got)
	}
	relative := resultText(t, read.Call(context.Background(), `{"file_path":"note.txt"}`))
	if !strings.Contains(relative, "absolute") {
		t.Fatalf("relative: %s", relative)
	}
	if err := os.Symlink(secret, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	linked := resultText(t, ReadFile{Roots: []string{root}}.Call(context.Background(), `{"file_path":"`+filepath.Join(root, "link")+`"}`))
	if !strings.Contains(linked, "not allowed") || strings.Contains(linked, "nope") {
		t.Fatalf("symlink: %s", linked)
	}
}

func TestEditFileRequiresOneMatch(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "note.txt")
	if err := os.WriteFile(path, []byte("alpha beta alpha"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit := EditFile{}
	missing := resultText(t, edit.Call(context.Background(), `{"file_path":"`+path+`","old_string":"gone","new_string":"x"}`))
	if !strings.Contains(missing, "not found") {
		t.Fatalf("missing: %s", missing)
	}
	many := resultText(t, edit.Call(context.Background(), `{"file_path":"`+path+`","old_string":"alpha","new_string":"A"}`))
	if !strings.Contains(many, "not unique") {
		t.Fatalf("many: %s", many)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "alpha beta alpha" {
		t.Fatalf("file changed: %q err=%v", body, err)
	}
	all := resultText(t, edit.Call(context.Background(), `{"file_path":"`+path+`","old_string":"alpha","new_string":"A","replace_all":true}`))
	if strings.HasPrefix(all, "error:") {
		t.Fatalf("replace all: %s", all)
	}
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "A beta A" {
		t.Fatalf("replaced = %q err=%v", body, err)
	}
	one := resultText(t, edit.Call(context.Background(), `{"file_path":"`+path+`","old_string":"beta","new_string":"BETA"}`))
	if strings.HasPrefix(one, "error:") {
		t.Fatalf("edit: %s", one)
	}
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "A BETA A" {
		t.Fatalf("edited = %q err=%v", body, err)
	}
}

func TestLocalBashReturnsOutputAndStopsChildren(t *testing.T) {
	root := t.TempDir()
	bash := LocalBash{}
	ok := resultText(t, bash.Call(context.Background(), `{"command":"echo hello","description":"print hello"}`))
	if ok != "exit:0\nstdout:hello\nstderr:" {
		t.Fatalf("echo: %q", ok)
	}
	plain := resultText(t, bash.Call(context.Background(), `{"command":"printf hi"}`))
	if plain != "exit:0\nstdout:hi\nstderr:" {
		t.Fatalf("printf: %q", plain)
	}
	failed := resultText(t, bash.Call(context.Background(), `{"command":"echo boom >&2; exit 3"}`))
	if failed != "exit:3\nstdout:\nstderr:boom\n" {
		t.Fatalf("exit: %q", failed)
	}

	ready := filepath.Join(root, "pid")
	var pid int
	var waitErr string
	result := resultText(t, func() []spec.Part {
		runCtx, cancel := context.WithCancel(context.Background())
		errCh := make(chan []spec.Part, 1)
		go func() {
			errCh <- LocalBash{Dir: root}.Call(runCtx, `{"command":"sleep 60 &\necho $! > pid\nwait\n"}`)
		}()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			body, err := os.ReadFile(ready)
			if err == nil {
				n, convErr := strconv.Atoi(strings.TrimSpace(string(body)))
				if convErr == nil && n > 0 {
					pid = n
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		cancel()
		parts := <-errCh
		if pid == 0 {
			waitErr = "command did not write the child pid"
		}
		return parts
	}())
	if waitErr != "" {
		t.Fatal(waitErr)
	}
	if !strings.Contains(result, "canceled") {
		t.Fatalf("cancel: %s", result)
	}
	if _, err := os.Stat(filepath.Join(".", "pid")); err == nil {
		t.Fatal("child pid was written into the process working directory")
	}
	waitProcessGone(t, pid)
}

func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("child %d still running", pid)
}

func TestReadFileEmptyAndNegativeLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty.txt")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	read := ReadFile{}
	got := resultText(t, read.Call(context.Background(), `{"file_path":"`+path+`"}`))
	if got != "" {
		t.Fatalf("empty file: %q", got)
	}
	past := resultText(t, read.Call(context.Background(), `{"file_path":"`+path+`","offset":1}`))
	if !strings.Contains(past, "past the end") {
		t.Fatalf("explicit offset: %s", past)
	}
	note := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(note, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	negative := resultText(t, read.Call(context.Background(), `{"file_path":"`+note+`","limit":-1}`))
	if !strings.Contains(negative, "limit must be >= 0") {
		t.Fatalf("negative limit: %s", negative)
	}
}

func TestLocalBashRejectsHugeTimeout(t *testing.T) {
	got := resultText(t, LocalBash{}.Call(context.Background(), `{"command":"sleep 30","timeout":9223372036855}`))
	if !strings.Contains(got, "timeout is too large") {
		t.Fatalf("huge timeout: %s", got)
	}
}

func TestLocalBashBackgroundStartErrorIgnoresCallerCancel(t *testing.T) {
	t.Setenv("PATH", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, input := range []string{
		`{"command":"sleep 30","run_in_background":true}`,
		`{"command":"sleep 30","run_in_background":true,"timeout":5000}`,
	} {
		got := resultText(t, LocalBash{}.Call(ctx, input))
		if !strings.Contains(got, `interpreter "bash" not found`) || strings.Contains(got, "context canceled") {
			t.Fatalf("start error: %s", got)
		}
	}
}

func TestResolveAllowedPathKeepsPermissionErrors(t *testing.T) {
	root := t.TempDir()
	blocked := filepath.Join(root, "blocked")
	if err := os.Mkdir(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0o700) })
	target := filepath.Join(blocked, "file.txt")
	_, readErr := resolveAllowedPath([]string{root}, target, false)
	_, writeErr := resolveAllowedPath([]string{root}, target, true)
	if readErr == nil || writeErr == nil {
		t.Fatalf("read %v write %v", readErr, writeErr)
	}
	if readErr.Error() == "path not found" || writeErr.Error() == "path is not allowed" {
		t.Fatalf("permission error was rewritten: read %v write %v", readErr, writeErr)
	}
	if readErr.Error() != writeErr.Error() {
		t.Fatalf("read and write differ: %v vs %v", readErr, writeErr)
	}
}

func TestLocalBashBackgroundTimeoutKillsChild(t *testing.T) {
	dir := t.TempDir()
	startedAt := time.Now()
	started := resultText(t, LocalBash{Dir: dir}.Call(context.Background(), `{"command":"sleep 30 & echo $! > pid","run_in_background":true,"timeout":200}`))
	bashPID(t, started)
	deadline := startedAt.Add(time.Second)
	var pid int
	for pid == 0 && time.Now().Before(deadline) {
		body, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err == nil {
			n, convErr := strconv.Atoi(strings.TrimSpace(string(body)))
			if convErr == nil && n > 1 {
				pid = n
			}
		}
		if pid == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("child pid was not written")
	}
	t.Cleanup(func() {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	})
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatal("timeout did not kill the background child")
	}
}

func TestLocalBashBackgroundKillsChildWhenLeaderExits(t *testing.T) {
	dir := t.TempDir()
	started := time.Now()
	notice := resultText(t, LocalBash{Dir: dir}.Call(context.Background(), `{"command":"sleep 30 & echo $! > pid","run_in_background":true,"timeout":10000}`))
	bashPID(t, notice)
	deadline := time.Now().Add(3 * time.Second)
	var pid int
	for pid == 0 && time.Now().Before(deadline) {
		body, err := os.ReadFile(filepath.Join(dir, "pid"))
		if err == nil {
			n, convErr := strconv.Atoi(strings.TrimSpace(string(body)))
			if convErr == nil && n > 1 {
				pid = n
			}
		}
		if pid == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("child pid was not written")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline = time.Now().Add(2 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatal("child was still running after the leader exited")
	}
	if time.Since(started) > 5*time.Second {
		t.Fatal("cleanup waited for the timeout")
	}
}

func TestLocalBashKillsChildWhenLeaderExits(t *testing.T) {
	dir := t.TempDir()
	started := time.Now()
	got := resultText(t, LocalBash{Dir: dir}.Call(context.Background(), `{"command":"sleep 30 >/dev/null 2>&1 & echo $! > pid"}`))
	if strings.HasPrefix(got, "error:") || !strings.Contains(got, "exit:0") {
		t.Fatalf("result: %s", got)
	}
	if time.Since(started) > 3*time.Second {
		t.Fatal("foreground call blocked on the child")
	}
	body, err := os.ReadFile(filepath.Join(dir, "pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(body)))
	if err != nil || pid <= 1 {
		t.Fatalf("pid: %q", body)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(2 * time.Second)
	for processAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processAlive(pid) {
		t.Fatal("child was still running after the leader exited")
	}
}
