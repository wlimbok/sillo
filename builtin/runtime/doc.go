// Package runtime 提供运行时状态、邮件、Promise 和事件节点。
// 具名输入对应的结构体字段是默认值，包含 Go 零值。input 出现同名字段时覆盖该默认值，显式零值也覆盖。
// 校验使用合并后的值。空白字符串会在合并后被拒绝，不会再被当成没传。
//
// Package runtime provides runtime state, mail, Promise, and event nodes.
// A struct field for a named input is its default, including the Go zero value. A same-named input overrides it, including an explicit zero.
// Validation uses the merged value. A blank string is rejected after merging and is not treated as omission.
package runtime
