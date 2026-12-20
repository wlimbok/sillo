package action

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/local"
	"github.com/wlimbok/sillo/internal/objects"
)

const (
	fileEncodingText   = "text"
	fileEncodingBase64 = "base64"
)

// FileRead 读取一个文件。合法 UTF-8 返回选中的原文，其它字节返回整文件的标准 base64。
// FileRead reads a file. Valid UTF-8 returns the selected text. Any other bytes return the whole file as standard base64.
//
// path、offset、limit 是 config 默认值。输入没有这个字段时用字段值，0 和空字符串也算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖。合并后 path 仍然是空白就失败。
// path, offset, and limit are config defaults. An omitted input uses that field, and 0 and an empty string count as given. An input that contains the field overrides it, including an explicit zero. A merged path that is still blank fails.
//
// 相对路径按这次执行时的进程工作目录做成绝对路径。绝对路径只做 Clean。不存在的父目录不会被创建。它不在构图时解析，也不裁剪空白，空白是路径的一部分。不限制 roots。
// A relative path is made absolute from the process working directory at this execution. An absolute path is only cleaned. Missing parent directories are not created. It is not resolved when the graph is built, and it does not trim whitespace. Whitespace is part of the path. Roots are not applied.
//
// offset 是从 1 开始的行号。小数向 0 取整，0 和负数都从第一行开始。limit 是返回的行数，小数向 0 取整，0 和负数表示一直读到文件末尾。offset 超过末尾、文件不存在、路径是目录，都让节点失败。offset 或 limit 要求按行截取时，文件必须是合法 UTF-8，否则失败。
// offset is the 1-based line number. A fractional value is truncated toward zero, and 0 or a negative value starts at the first line. limit is how many lines to return. A fractional value is truncated toward zero, and 0 or a negative value reads through the end. An offset past the end, a missing file, and a directory fail the node. When offset or limit selects lines, the file must be valid UTF-8, or the node fails.
//
// content 是选中范围的原文，或整文件的标准 base64。encoding 是 text 或 base64。原文保留其中的换行，不加行号，也不返回 parts。不接受 data URL。取消使用 task context。checkpoint 只保留 task 输入，恢复后重新执行。文件以当前用户权限读取，不是 sandbox。
// content is the selected text, or the whole file as standard base64. encoding is text or base64. Text keeps its newlines. It does not add line numbers and does not return parts. A data URL is not accepted. Cancel uses the task context. A checkpoint keeps the task input only. Resume runs the node again. The file is read as the current user. This is not a sandbox.
type FileRead struct {
	Path   string `json:"path,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func (node FileRead) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"path":   objects.NewValue(node.Path),
		"offset": objects.NewValue(node.Offset),
		"limit":  objects.NewValue(node.Limit),
	})
	path, err := filePath(input)
	if err != nil {
		return nil, err
	}
	offset, err := requireInteger(input, "offset")
	if err != nil {
		return nil, err
	}
	limit, err := requireInteger(input, "limit")
	if err != nil {
		return nil, err
	}
	data, err := local.Read(path)
	if err != nil {
		return nil, err
	}
	if utf8.Valid(data) {
		content, err := selectedText(string(data), offset, limit)
		if err != nil {
			return nil, err
		}
		return fileContent(content, fileEncodingText), nil
	}
	if offset != 0 || limit > 0 {
		return nil, fmt.Errorf("offset and limit require text")
	}
	return fileContent(base64.StdEncoding.EncodeToString(data), fileEncodingBase64), nil
}

// FileWrite 创建或完整替换一个文件。
// FileWrite creates or fully replaces a file.
//
// path、content 和 encoding 是 config 默认值。输入没有这个字段时用字段值，空字符串也算已经给出；输入里出现这个字段就覆盖，显式空字符串也会覆盖。合并后 path 仍然是空白就失败。content 可以是空字符串，那就是一个空文件。
// path, content, and encoding are config defaults. An omitted input uses that field, and an empty string counts as given. An input that contains the field overrides it, including an explicit empty string. A merged path that is still blank fails. content may be an empty string, which writes an empty file.
//
// encoding 为空或 text 时，content 按字符串的字节写入。base64 时，content 必须是标准 base64，先解码再写入；解码失败就让节点失败。不接受 data URL。其它 encoding 失败。
// An empty encoding or text writes the bytes of the content string. base64 requires standard base64 and decodes it before writing. Invalid base64 fails the node. A data URL is not accepted. Any other encoding fails.
//
// 路径规则和 FileRead 相同。缺少的父目录会创建。已有文件按 0644 覆盖。路径是目录时失败。输出 path 是写入后的绝对路径。
// Path rules match FileRead. Missing parent directories are created. An existing file is overwritten with mode 0644. A directory path fails. The output path is the absolute path written.
//
// 取消使用 task context。checkpoint 只保留 task 输入，恢复后重新执行。文件以当前用户权限写入，不是 sandbox。
// Cancel uses the task context. A checkpoint keeps the task input only. Resume runs the node again. The file is written as the current user. This is not a sandbox.
type FileWrite struct {
	Path     string `json:"path,omitempty"`
	Content  string `json:"content,omitempty"`
	Encoding string `json:"encoding,omitempty"`
}

func (node FileWrite) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"path":     objects.NewValue(node.Path),
		"content":  objects.NewValue(node.Content),
		"encoding": objects.NewValue(node.Encoding),
	})
	path, err := filePath(input)
	if err != nil {
		return nil, err
	}
	content, err := validation.InputOrZero[string](input, "content")
	if err != nil {
		return nil, err
	}
	encoding, err := validation.InputOrZero[string](input, "encoding")
	if err != nil {
		return nil, err
	}
	body, err := fileBytes(content, encoding)
	if err != nil {
		return nil, err
	}
	if err = local.Write(path, body); err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"path": objects.NewValue(path)}, nil
}

// FileEdit 替换现有文本文件里的一段原文。
// FileEdit replaces a span in an existing text file.
//
// path、oldString、newString、replaceAll 是 config 默认值。输入没有这个字段时用字段值，0、false 和空字符串也算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖。
// path, oldString, newString, and replaceAll are config defaults. An omitted input uses that field, and 0, false, and an empty string count as given. An input that contains the field overrides it, including an explicit zero.
//
// oldString 不能是空字符串，也不能和 newString 相同。它必须和文件里的文本完全一致，包括空白。replaceAll 为 false 时必须恰好出现一次，否则节点失败且文件不变。replaceAll 为 true 时替换每一次。newString 可以是空字符串，用来删掉匹配的原文。文件权限保持不变。
// oldString must be non-empty and must differ from newString. It must match the file exactly, including whitespace. When replaceAll is false it must occur exactly once, or the node fails and the file stays unchanged. When replaceAll is true every occurrence is replaced. newString may be empty, which deletes the match. The file mode is kept.
//
// 路径规则和 FileRead 相同。文件不存在、路径是目录、内容不是合法 UTF-8，都让节点失败。输出 path 是绝对路径，count 是替换次数。不返回 parts。
// Path rules match FileRead. A missing file, a directory, and text that is not valid UTF-8 fail the node. The output path is the absolute path, and count is the number of replacements. It does not return parts.
//
// 取消使用 task context。checkpoint 只保留 task 输入，恢复后重新执行。文件以当前用户权限修改，不是 sandbox。
// Cancel uses the task context. A checkpoint keeps the task input only. Resume runs the node again. The file is changed as the current user. This is not a sandbox.
type FileEdit struct {
	Path       string `json:"path,omitempty"`
	OldString  string `json:"oldString,omitempty"`
	NewString  string `json:"newString,omitempty"`
	ReplaceAll bool   `json:"replaceAll,omitempty"`
}

func (node FileEdit) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"path":       objects.NewValue(node.Path),
		"oldString":  objects.NewValue(node.OldString),
		"newString":  objects.NewValue(node.NewString),
		"replaceAll": objects.NewValue(node.ReplaceAll),
	})
	path, err := filePath(input)
	if err != nil {
		return nil, err
	}
	oldString, err := validation.RequireInputType[string](input, "oldString", "string")
	if err != nil {
		return nil, err
	}
	newString, err := validation.InputOrZero[string](input, "newString")
	if err != nil {
		return nil, err
	}
	replaceAll, err := validation.InputOrZero[bool](input, "replaceAll")
	if err != nil {
		return nil, err
	}
	if oldString == "" {
		return nil, fmt.Errorf("input %q is required", "oldString")
	}
	if oldString == newString {
		return nil, fmt.Errorf("input %q and %q are identical", "oldString", "newString")
	}
	count, err := local.EditFile(path, oldString, newString, replaceAll)
	if err != nil {
		if errors.Is(err, local.ErrNotFound) {
			return nil, fmt.Errorf("oldString not found")
		}
		var many local.MultipleMatchesError
		if errors.As(err, &many) {
			return nil, fmt.Errorf("oldString is not unique: %d matches", many.Count)
		}
		return nil, err
	}
	return map[string]*objects.Value{
		"path":  objects.NewValue(path),
		"count": objects.NewValue(count),
	}, nil
}

func filePath(input map[string]*objects.Value) (string, error) {
	path, err := validation.RequireNonBlankStringInput(input, "path")
	if err != nil {
		return "", err
	}
	return filepath.Abs(path)
}

func requireInteger(input map[string]*objects.Value, key string) (int, error) {
	value, err := validation.InputOrZero[float64](input, key)
	if err != nil {
		return 0, err
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("input %q must be a number", key)
	}
	value = math.Trunc(value)
	if value < 0 {
		return 0, nil
	}
	if value > float64(math.MaxInt) {
		return math.MaxInt, nil
	}
	return int(value), nil
}

func fileBytes(content, encoding string) ([]byte, error) {
	switch encoding {
	case "", fileEncodingText:
		return []byte(content), nil
	case fileEncodingBase64:
		decoded, err := base64.StdEncoding.Strict().DecodeString(content)
		if err != nil {
			return nil, fmt.Errorf("input %q is not valid base64", "content")
		}
		return decoded, nil
	default:
		return nil, fmt.Errorf("input %q must be text or base64", "encoding")
	}
}

func fileContent(content, encoding string) map[string]*objects.Value {
	return map[string]*objects.Value{
		"content":  objects.NewValue(content),
		"encoding": objects.NewValue(encoding),
	}
}

func selectedText(text string, offset, limit int) (string, error) {
	start := offset
	if start == 0 {
		start = 1
	}
	if start < 1 {
		start = 1
	}
	lineCount, ended := textLineCount(text)
	if lineCount == 0 {
		if start == 1 {
			return "", nil
		}
		return "", fmt.Errorf("offset %d is past the end of the file (0 lines)", start)
	}
	if start > lineCount {
		return "", fmt.Errorf("offset %d is past the end of the file (%d lines)", start, lineCount)
	}
	end := lineCount
	remaining := lineCount - start + 1
	if limit > 0 && limit < remaining {
		end = start - 1 + limit
	}
	parts := strings.Split(text, "\n")
	content := strings.Join(parts[start-1:end], "\n")
	if end < lineCount || ended {
		content += "\n"
	}
	return content, nil
}

func textLineCount(text string) (int, bool) {
	if text == "" {
		return 0, false
	}
	ended := strings.HasSuffix(text, "\n")
	count := strings.Count(text, "\n")
	if !ended {
		count++
	}
	return count, ended
}
