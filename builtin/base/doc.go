// Package base 提供值、对象、数组、字符串、数值和分支节点。
// 具名输入对应的结构体字段是默认值，包含 Go 零值。input 出现同名字段时覆盖该默认值，显式零值也覆盖。
// 校验使用合并后的值。开放输入不能做成结构体字段。没传和零值含义不同时，单一类型用指针：nil 表示没写，指向的零值才是写下的值。一个指针装不下的值用 any：nil 表示没写，非 nil 的 0、空字符串、空对象和空数组是写下的值。map 和 slice 用 nil 表示没写，非 nil 的空值是写下的值。键不存在或显式 nil 都是没传，用字段值。键存在且值不是 nil 时用输入，显式零值也覆盖。
//
// Package base provides value, object, array, string, number, and branch nodes.
// A struct field for a named input is its default, including the Go zero value. A same-named input overrides it, including an explicit zero.
// Validation uses the merged value. Open inputs are not struct fields. When absence and zero mean different things, a single type uses a pointer: nil means unset, and a pointed-to zero is a written value. A value one pointer cannot hold uses any: nil means unset, and a non-nil 0, empty string, empty object, or empty array is written. A map or slice uses nil for unset, and a non-nil empty value is written. A missing key and an explicit nil both count as omitted and use the field. A present non-nil value uses the input, and an explicit zero overrides the field.
package base
