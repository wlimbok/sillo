package tools

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/cmdtree"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/local"
)

// ReadFile 读取文本、图片、PDF 和 Jupyter notebook。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// ReadFile reads text, images, PDFs, and Jupyter notebooks. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// file_path 必须是绝对路径。文本用 offset 和 limit，PDF 用 pages。它不重试，失败写在返回文本里。
// file_path must be absolute. Text uses offset and limit. PDFs use pages. It does not retry, and a failure is written into the returned text.
type ReadFile struct {
	Roots []string
}

func (tool ReadFile) Def() spec.ToolDef {
	return spec.ToolDef{
		Name: "ReadFile",
		Description: "Read a file. file_path must be an absolute path. " +
			"Text is returned in cat -n format. offset is the 1-based starting line, and omitting it starts at the first line. " +
			"limit is how many lines to read; omit it to read through the end. " +
			"Images return image content. PDFs use pages. Jupyter notebooks return their cells. " +
			"Do not use this for a directory.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"file_path": jsonschema.String("absolute path").Value(),
			"offset":    jsonschema.Integer("1-based line to start at; omit to start at the first line").Value(),
			"limit":     jsonschema.Integer("number of lines to read; omit to read through the end").Value(),
			"pages":     jsonschema.String("PDF page range, such as 1-5; ignored unless the file is a PDF").Value(),
		}).WithRequired([]string{"file_path"}).WithAdditionalBool(false).Value(),
	}
}

func (tool ReadFile) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		FilePath string `json:"file_path"`
		Offset   int    `json:"offset"`
		Limit    int    `json:"limit"`
		Pages    string `json:"pages"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if args.Offset < 0 {
		return toolError(fmt.Errorf("offset must be >= 1"))
	}
	if args.Limit < 0 {
		return toolError(fmt.Errorf("limit must be >= 0"))
	}
	start := args.Offset
	if start == 0 {
		start = 1
	}
	limit := args.Limit
	if limit == 0 {
		limit = int(^uint(0) >> 1)
	}
	path, err := resolveAllowedPath(tool.Roots, args.FilePath, false)
	if err != nil {
		return toolError(err)
	}
	data, err := local.Read(path)
	if err != nil {
		return toolError(err)
	}
	switch {
	case isNotebook(path):
		return readNotebook(data)
	case isPDF(path, data):
		return readPDF(data, args.Pages)
	case isImage(path, data):
		return readImage(path, data)
	}
	if !utf8.Valid(data) {
		return toolError(fmt.Errorf("file is not valid text"))
	}
	lines := splitLines(string(data))
	if len(lines) == 0 {
		if args.Offset > 0 {
			return toolError(fmt.Errorf("offset %d is past the end of the file (0 lines)", args.Offset))
		}
		return textResult("")
	}
	if start > len(lines) {
		return toolError(fmt.Errorf("offset %d is past the end of the file (%d lines)", start, len(lines)))
	}
	end := len(lines)
	if limit < len(lines)-(start-1) {
		end = start - 1 + limit
	}
	truncated := end < len(lines)
	var b strings.Builder
	for i := start - 1; i < end; i++ {
		fmt.Fprintf(&b, "%6d\t%s\n", i+1, lines[i])
	}
	if truncated {
		fmt.Fprintf(&b, "\nFile truncated. %d lines not shown. Use offset %d to continue.\n", len(lines)-end, end+1)
	}
	return textResult(b.String())
}

// WriteFile 创建或完整替换一个文本文件。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// WriteFile creates or fully replaces a text file. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// file_path 必须是绝对路径。缺少的父目录会创建。它不重试。
// file_path must be absolute. Missing parent directories are created. It does not retry.
type WriteFile struct {
	Roots []string
}

func (tool WriteFile) Def() spec.ToolDef {
	return spec.ToolDef{
		Name: "WriteFile",
		Description: "Create or fully replace a file. file_path must be an absolute path. " +
			"content is the full new file. This overwrites an existing file. Prefer editFile for a partial change.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"file_path": jsonschema.String("absolute path").Value(),
			"content":   jsonschema.String("full new file contents").Value(),
		}).WithRequired([]string{"file_path", "content"}).WithAdditionalBool(false).Value(),
	}
}

func (tool WriteFile) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		FilePath string `json:"file_path"`
		Content  string `json:"content"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	path, err := resolveAllowedPath(tool.Roots, args.FilePath, true)
	if err != nil {
		return toolError(err)
	}
	if err := local.Write(path, []byte(args.Content)); err != nil {
		return toolError(err)
	}
	return textResult("Wrote " + path)
}

// EditFile 替换现有文本文件里的一段原文。Roots 是允许的目录。为空时不限制路径。路径必须落在其中一个目录里。工具说明不写这个限制。
// EditFile replaces a span in an existing text file. Roots lists the allowed directories. An empty list does not restrict paths. A path must stay inside one of them. The tool description does not state this limit.
//
// old_string 必须和文件里的文本完全一致，包括空白。replace_all 为 false 时必须恰好出现一次，否则失败且文件不变。replace_all 为 true 时替换每一次。它不重试。
// old_string must match the file exactly, including whitespace. When replace_all is false it must occur exactly once, or the call fails and the file stays unchanged. When replace_all is true every occurrence is replaced. It does not retry.
type EditFile struct {
	Roots []string
}

func (tool EditFile) Def() spec.ToolDef {
	return spec.ToolDef{
		Name: "EditFile",
		Description: "Replace exact text in an existing file. file_path must be an absolute path. " +
			"old_string must be non-empty, differ from new_string, and match the file exactly, including indentation. " +
			"The edit fails when old_string is not found. " +
			"It also fails when old_string appears more than once, unless replace_all is true. " +
			"The file is left unchanged on failure.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"file_path":   jsonschema.String("absolute path").Value(),
			"old_string":  jsonschema.String("exact non-empty text to replace; it must differ from new_string").Value(),
			"new_string":  jsonschema.String("replacement text; empty deletes the match").Value(),
			"replace_all": jsonschema.Boolean("replace every occurrence; default false, which requires exactly one match").WithDefault(false).Value(),
		}).WithRequired([]string{"file_path", "old_string", "new_string"}).WithAdditionalBool(false).Value(),
	}
}

func (tool EditFile) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		FilePath   string `json:"file_path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if args.OldString == "" {
		return toolError(fmt.Errorf("old_string is required"))
	}
	if args.OldString == args.NewString {
		return toolError(fmt.Errorf("old_string and new_string are identical"))
	}
	path, err := resolveAllowedPath(tool.Roots, args.FilePath, false)
	if err != nil {
		return toolError(err)
	}
	count, err := local.EditFile(path, args.OldString, args.NewString, args.ReplaceAll)
	if err != nil {
		if errors.Is(err, local.ErrNotFound) {
			return toolError(fmt.Errorf("old_string not found"))
		}
		var many local.MultipleMatchesError
		if errors.As(err, &many) {
			return toolError(fmt.Errorf("old_string is not unique: %d matches", many.Count))
		}
		return toolError(err)
	}
	if args.ReplaceAll {
		return textResult(fmt.Sprintf("Updated %s (%d replacements)", path, count))
	}
	return textResult("Updated " + path)
}

// LocalBash 执行本机 bash -c。Dir 是启动目录。为空时从进程工作目录启动。每次调用都不保留上一次的工作目录。Dir 不限制路径。
// LocalBash runs host bash -c. Dir is the start directory. An empty Dir starts in the process working directory. Each call does not keep the previous working directory. Dir does not restrict paths.
//
// 结果是一段文本：exit:<code>、stdout:<内容>、stderr:<内容>。每个标签单独起一行，内容紧跟冒号。0 和非零退出码都写在这段文本里。timeout 是毫秒，不传或不是正数就不限时。调用方启动的是这个 bash。它结束或被取消时，杀掉它所在的进程组。前台时，取消或超时会结束这个 bash。后台时，调用方取消不会结束它，只有正数 timeout 会结束它。它不重试，也不是 sandbox。Windows 上同样是 bash -c，PATH 里需要有 bash.exe。
// The result is one text: exit:<code>, stdout:<bytes>, and stderr:<bytes>. Each label starts a line and the bytes follow the colon. Both 0 and a non-zero exit stay in that text. timeout is milliseconds. Omitting it or passing a non-positive value does not apply a time limit. The caller starts this bash. When it exits or is canceled, its process group is killed. In the foreground, cancel or timeout stops this bash. In the background, canceling the caller does not stop it, and only a positive timeout does. It does not retry, and it is not a sandbox. Windows runs the same bash -c and needs bash.exe on PATH.
type LocalBash struct {
	Dir string
}

func (tool LocalBash) Def() spec.ToolDef {
	return spec.ToolDef{
		Name: "LocalBash",
		Description: "Run one bash command. Each call does not keep the previous working directory. command must be non-empty. " +
			"timeout is milliseconds. Omit it or pass a non-positive value to apply no time limit. " +
			"run_in_background starts the command and returns only a start notice, not the command output. Canceling the caller does not stop it; only a positive timeout does. " +
			"When the command exits or is canceled, its process group is killed. " +
			"Without run_in_background, the result is one text: a line exit:<code>, then stdout:<bytes>, then stderr:<bytes>. Each label starts a line. A non-zero exit stays in that text. " +
			"Windows runs the same bash -c and needs bash.exe on PATH. " +
			"Do not use this to read or edit files; use readFile, writeFile, and editFile.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"command":           jsonschema.String("non-empty bash command to run").Value(),
			"timeout":           jsonschema.Integer("milliseconds before the command is killed; omit or use a non-positive value for no time limit").Value(),
			"description":       jsonschema.String("short label for the command; not passed to the shell").Value(),
			"run_in_background": jsonschema.Boolean("return a start notice without waiting for or returning the output").WithDefault(false).Value(),
		}).WithRequired([]string{"command"}).WithAdditionalBool(false).Value(),
	}
}

func (tool LocalBash) Call(ctx context.Context, input string) []spec.Part {
	var args struct {
		Command         string `json:"command"`
		Timeout         int    `json:"timeout"`
		Description     string `json:"description"`
		RunInBackground bool   `json:"run_in_background"`
	}
	if err := decodeToolArgs(input, &args); err != nil {
		return toolError(err)
	}
	if strings.TrimSpace(args.Command) == "" {
		return toolError(fmt.Errorf("command is required"))
	}
	dir := strings.TrimSpace(tool.Dir)
	var err error
	if dir == "" {
		dir, err = os.Getwd()
	} else {
		dir, err = filepath.Abs(dir)
	}
	if err != nil {
		return toolError(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return toolError(err)
	}
	if !info.IsDir() {
		return toolError(fmt.Errorf("workspace is not a directory"))
	}
	parent := ctx
	if args.RunInBackground {
		parent = context.WithoutCancel(ctx)
	}
	runCtx := parent
	cancel := func() {}
	var timeout time.Duration
	if args.Timeout > 0 {
		if int64(args.Timeout) > int64(math.MaxInt64/time.Millisecond) {
			return toolError(fmt.Errorf("timeout is too large"))
		}
		timeout = time.Duration(args.Timeout) * time.Millisecond
		runCtx, cancel = context.WithTimeout(parent, timeout)
	}
	if args.RunInBackground {
		cmd := exec.CommandContext(runCtx, "bash", "-c", args.Command)
		cmd.Dir = dir
		cmd.WaitDelay = 2 * time.Second
		tree, err := cmdtree.New(cmd)
		if err != nil {
			cancel()
			return toolError(err)
		}
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if err = cmd.Start(); err != nil {
			cause := runCtx.Err()
			cancel()
			tree.Release()
			if errors.Is(cause, context.DeadlineExceeded) {
				return toolError(fmt.Errorf("command timed out after %s", timeout))
			}
			if cause != nil {
				return toolError(cause)
			}
			if errors.Is(err, exec.ErrNotFound) {
				return toolError(fmt.Errorf("interpreter %q not found", "bash"))
			}
			return toolError(fmt.Errorf("start bash: %w", err))
		}
		if err = tree.Adopt(); err != nil {
			cause := runCtx.Err()
			_ = tree.Kill()
			_ = cmd.Wait()
			cancel()
			tree.Release()
			if errors.Is(cause, context.DeadlineExceeded) {
				return toolError(fmt.Errorf("command timed out after %s", timeout))
			}
			if cause != nil {
				return toolError(cause)
			}
			return toolError(fmt.Errorf("start bash: %w", err))
		}
		id := fmt.Sprintf("bash-%d", cmd.Process.Pid)
		go func() {
			defer tree.Release()
			defer cancel()
			// 主进程退出后 CommandContext 不再调用 Kill。超时先到时，在 Wait 返回前杀掉进程组。
			// After the leader exits, CommandContext does not call Kill again. If the timeout fires first, the process group is killed before Wait returns.
			waitDone := make(chan struct{})
			go tree.KillWhenDone(runCtx, waitDone)
			_ = cmd.Wait()
			close(waitDone)
			_ = tree.Kill()
		}()
		return textResult("started " + id)
	}
	defer cancel()
	stdout, stderr, code, err := local.Run(runCtx, args.Command, dir)
	if err != nil {
		if ctx.Err() != nil {
			return toolError(ctx.Err())
		}
		if runCtx.Err() != nil {
			return toolError(fmt.Errorf("command timed out after %s", timeout))
		}
		return toolError(err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "exit:%d\nstdout:", code)
	b.Write(stdout)
	if len(stdout) == 0 || stdout[len(stdout)-1] != '\n' {
		b.WriteByte('\n')
	}
	b.WriteString("stderr:")
	b.Write(stderr)
	return textResult(b.String())
}
