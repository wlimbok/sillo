// Package local 是本机文件动作。不经过工具或图也能调用。
// Package local holds local file actions. They can be used without a tool or a graph.
package local

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// ErrNotFound 表示要替换的原文不在文件里。
// ErrNotFound means the text to replace is not in the file.
var ErrNotFound = errors.New("not found")

// MultipleMatchesError 表示要替换的原文出现了多次。
// MultipleMatchesError means the text to replace appears more than once.
type MultipleMatchesError struct {
	Count int
}

func (e MultipleMatchesError) Error() string {
	return fmt.Sprintf("not unique: %d matches", e.Count)
}

// Read 读取一个文件的字节。路径是目录时失败。
// Read reads a file's bytes. A directory path fails.
func Read(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("path is a directory")
	}
	return os.ReadFile(path)
}

// Write 创建或完整替换一个文件。缺少的父目录会创建。新文件是 0644。已有文件只换内容，权限保持不变。路径是目录时失败。
// Write creates or fully replaces a file. Missing parent directories are created. A new file is mode 0644. An existing file keeps its mode and only the contents are replaced. A directory path fails.
func Write(path string, body []byte) error {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return fmt.Errorf("path is a directory")
	}
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, body, 0o644)
}

// EditFile 替换现有文本文件里的一段原文。old 必须已经非空，且和 new 不同。
// 它必须和文件里的文本完全一致。all 为 false 时必须恰好出现一次，否则失败且文件不变。all 为 true 时替换每一次。文件权限保持不变。
// EditFile replaces a span in an existing text file. old must already be non-empty and differ from new.
// It must match the file exactly. When all is false it must occur exactly once, or the file stays unchanged. When all is true every occurrence is replaced. The file mode is kept.
func EditFile(path, old, new string, all bool) (int, error) {
	if old == "" {
		return 0, fmt.Errorf("old is required")
	}
	if old == new {
		return 0, fmt.Errorf("old and new are identical")
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if info.IsDir() {
		return 0, fmt.Errorf("path is a directory")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	if !utf8.Valid(data) {
		return 0, fmt.Errorf("file is not valid text")
	}
	text := string(data)
	count := strings.Count(text, old)
	if count == 0 {
		return 0, ErrNotFound
	}
	if count != 1 && !all {
		return 0, MultipleMatchesError{Count: count}
	}
	updated := strings.Replace(text, old, new, 1)
	if all {
		updated = strings.ReplaceAll(text, old, new)
	}
	if err = os.WriteFile(path, []byte(updated), info.Mode().Perm()); err != nil {
		return 0, err
	}
	return count, nil
}
