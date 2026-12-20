package base

import (
	"context"
	"path/filepath"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/objects"
)

// PathAbs 返回 path 的绝对路径。
// PathAbs returns the absolute path of path.
//
// path 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// path is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 空字符串是这次执行时的进程工作目录。相对路径拼在这个目录后面。绝对路径只做 Clean。不存在的路径也会返回。读不到进程工作目录时失败。它不裁剪空白，空白是路径的一部分。
// An empty string is the process working directory at this execution. A relative path is joined to that directory. An absolute path is only cleaned. A path that does not exist is still returned. Failure to read the process working directory fails the node. It does not trim whitespace. Whitespace is part of the path.
type PathAbs struct {
	Path string `json:"path,omitempty"`
}

func (n PathAbs) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"path": objects.NewValue(n.Path),
	})
	path, err := validation.InputOrZero[string](input, "path")
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"result": objects.NewValue(resolved)}, nil
}
