// Package action 提供会碰到进程外部的节点，包括 HTTP 请求、本机脚本、bash 命令，以及文件的读取、整文件写入和文本精确替换。
// 具名输入对应的结构体字段是默认值，包含 Go 零值。input 出现同名字段时覆盖该默认值，显式零值也覆盖。
// 校验使用合并后的值。必须非空的字符串在合并后仍为空白时失败，不会再被当成没传。文件内容可以是空字符串。
//
// Package action provides nodes that reach outside the process, including HTTP requests, host scripts, bash commands, and file read, full-file write, and exact text replace.
// A struct field for a named input is its default, including the Go zero value. A same-named input overrides it, including an explicit zero.
// Validation uses the merged value. A string that must be non-empty fails when it is still blank after merging, and is not treated as omission. File content may be an empty string.
package action
