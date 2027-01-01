package local

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wlimbok/sillo/internal/cmdtree"
)

// StartDir 解析进程的启动目录。去掉空白后为空时，用这次调用时的进程工作目录。非空时先做成绝对路径。结果必须是目录。
// StartDir resolves the directory a process starts in. After trimming, an empty value uses the process working directory at this call. A non-empty value is made absolute first. The result must be a directory.
func StartDir(dir string) (string, error) {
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

// Run 用本机 bash -c 执行一条命令，返回 stdout、stderr 和退出码。
// 非零退出码不是错误。调用方启动的是这个 bash。取消使用 ctx。这个 bash 结束或被取消时，杀掉它所在的进程组。
// Run executes one command with the local bash -c and returns stdout, stderr, and the exit code.
// A non-zero exit code is not an error. The caller starts this bash. Cancel uses ctx. When this bash exits or is canceled, its process group is killed.
func Run(ctx context.Context, command, dir string) ([]byte, []byte, int, error) {
	stdout, stderr, code, err := Command(ctx, []string{"bash", "-c", command}, dir, nil)
	return []byte(stdout), []byte(stderr), code, err
}

// Command 启动 argv 并等待它结束，返回 stdout、stderr 和退出码。
// 非零退出码不是错误。onLine 不是 nil 时，stdout 每读完一行就调用一次，参数不含行尾换行。调用方启动的是 argv[0]。取消使用 ctx。这个进程结束或被取消时，杀掉它所在的进程组。
// Command starts argv and waits for it to exit, returning stdout, stderr, and the exit code.
// A non-zero exit code is not an error. When onLine is not nil, it is called for each completed stdout line, without the trailing newline. The caller starts argv[0]. Cancel uses ctx. When this process exits or is canceled, its process group is killed.
func Command(ctx context.Context, argv []string, dir string, onLine func(string)) (string, string, int, error) {
	name := argv[0]
	cmd := exec.CommandContext(ctx, name, argv[1:]...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	tree, err := cmdtree.New(cmd)
	if err != nil {
		return "", "", 0, fmt.Errorf("start %s: %w", name, err)
	}
	defer tree.Release()
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", 0, fmt.Errorf("start %s: %w", name, err)
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return "", "", 0, fmt.Errorf("start %s: %w", name, err)
	}
	if err = cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return "", "", 0, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return "", "", 0, fmt.Errorf("interpreter %q not found", name)
		}
		return "", "", 0, fmt.Errorf("start %s: %w", name, err)
	}
	if err = tree.Adopt(); err != nil {
		_ = tree.Kill()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return "", "", 0, ctx.Err()
		}
		return "", "", 0, fmt.Errorf("start %s: %w", name, err)
	}
	var stderr bytes.Buffer
	var stdout string
	var stdoutErr, stderrErr error
	var readers sync.WaitGroup
	readers.Add(2)
	go func() {
		defer readers.Done()
		_, stderrErr = io.Copy(&stderr, stderrPipe)
	}()
	go func() {
		defer readers.Done()
		stdout, stdoutErr = readStdoutLines(stdoutPipe, onLine)
	}()
	waitDone := make(chan struct{})
	go tree.KillWhenDone(ctx, waitDone)
	waitErr := cmd.Wait()
	close(waitDone)
	// 主进程已经结束。杀掉它所在的进程组。
	// The leader has exited. Kill its process group.
	_ = tree.Kill()
	readers.Wait()
	if ctx.Err() != nil {
		return "", "", 0, ctx.Err()
	}
	// 主进程已经退出但后台进程还占着管道时，Wait 到 WaitDelay 会关掉管道。这不是命令失败。
	// When the leader has exited and a background process still holds the pipes, Wait closes them after WaitDelay. That is not a command failure.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}
	if stdoutErr != nil {
		return "", "", 0, stdoutErr
	}
	if stderrErr != nil {
		return "", "", 0, stderrErr
	}
	code := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			return "", "", 0, waitErr
		}
		code = exitErr.ExitCode()
	}
	return stdout, stderr.String(), code, nil
}

func readStdoutLines(r io.Reader, onLine func(string)) (string, error) {
	var buf bytes.Buffer
	reader := bufio.NewReader(r)
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			buf.WriteString(line)
			if onLine != nil {
				eventLine := strings.TrimRight(line, "\r\n")
				if eventLine != "" {
					onLine(eventLine)
				}
			}
		}
		if err == io.EOF {
			return buf.String(), nil
		}
		if err != nil {
			return "", err
		}
	}
}

// Script 用本机 python3 或 node 执行一段 python 或 javascript。stdin 原样写入。返回 stdout。
// 非零退出返回错误，其中带上 stderr。调用方启动的是这个解释器进程。取消使用 ctx。这个进程结束或被取消时，杀掉它所在的进程组。
// Script runs a python program with the local python3, or a javascript program with the local node. stdin is written as given. It returns stdout.
// A non-zero exit returns an error that includes stderr. The caller starts this interpreter process. Cancel uses ctx. When this process exits or is canceled, its process group is killed.
func Script(ctx context.Context, language, source, dir string, stdin []byte) ([]byte, error) {
	command, ok := scriptCommands[language]
	if !ok {
		return nil, fmt.Errorf("unsupported language %q", language)
	}
	path, err := writeScriptFile(command.suffix, source)
	if err != nil {
		return nil, err
	}
	defer os.Remove(path)
	cmd := exec.CommandContext(ctx, command.bin, path)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.WaitDelay = 2 * time.Second
	tree, err := cmdtree.New(cmd)
	if err != nil {
		return nil, fmt.Errorf("start script: %w", err)
	}
	defer tree.Release()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("interpreter %q not found", command.bin)
		}
		return nil, fmt.Errorf("start script: %w", err)
	}
	if err = tree.Adopt(); err != nil {
		_ = tree.Kill()
		_ = cmd.Wait()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("start script: %w", err)
	}
	waitDone := make(chan struct{})
	go tree.KillWhenDone(ctx, waitDone)
	waitErr := cmd.Wait()
	close(waitDone)
	// 解释器进程已经结束。杀掉它所在的进程组。
	// The interpreter process has exited. Kill its process group.
	_ = tree.Kill()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// 主进程已经退出但后台进程还占着管道时，Wait 到 WaitDelay 会关掉管道。这不是脚本失败。
	// When the leader has exited and a background process still holds the pipes, Wait closes them after WaitDelay. That is not a script failure.
	if errors.Is(waitErr, exec.ErrWaitDelay) {
		waitErr = nil
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			return nil, scriptExitError(exitErr.ExitCode(), stderr.Bytes())
		}
		return nil, waitErr
	}
	return stdout.Bytes(), nil
}

type scriptCommand struct {
	bin    string
	suffix string
}

var scriptCommands = map[string]scriptCommand{
	"python":     {bin: "python3", suffix: ".py"},
	"javascript": {bin: "node", suffix: ".js"},
}

func writeScriptFile(suffix, source string) (string, error) {
	file, err := os.CreateTemp("", "workflow-script-*"+suffix)
	if err != nil {
		return "", fmt.Errorf("start script: %w", err)
	}
	path := file.Name()
	_, writeErr := io.WriteString(file, source)
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		os.Remove(path)
		if writeErr != nil {
			return "", fmt.Errorf("start script: %w", writeErr)
		}
		return "", fmt.Errorf("start script: %w", closeErr)
	}
	return path, nil
}

func scriptExitError(code int, stderr []byte) error {
	text := strings.TrimSpace(string(stderr))
	if text == "" {
		return fmt.Errorf("script exited %d", code)
	}
	return fmt.Errorf("script exited %d: %s", code, text)
}
