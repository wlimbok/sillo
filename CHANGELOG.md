# Changelog

## 0.1.0 - 2026-12-23

首次公开发布。

- 面向 AI 应用的 Go 图运行时。一张图里组合 Go 代码、模型调用、工具和流程控制。模型由调用方提供。
- frame 隔离一段并发执行，并持有自己的 cargo、信箱和 Promise。mail 向指定 frame 投递消息。
- 运行可以暂停、按策略重试。提供 `Storer` 后，可以从检查点恢复。
- 嵌套图是独立的 runtime，有自己的 RunId。仍保留的子运行可以按 RunId 查看，并接收 mail。
- `objects` 是公开包。`Message`、`Part`、`ToolCall` 和 `Usage` 带有 JSON 字段名。
- `sillo.NewAgent` 是一张可以直接使用的示例 Agent 图，不在 `v0.1` 的稳定承诺里。
- `v0.1` 稳住 `Launch`、frame、mail、检查点和 RunId。后续 `v0.1.x` 不改变它们的含义。
- 许可证是 MIT。需要 Go 1.25 或更高版本。

## 0.1.0 - 2026-12-23

Initial public release.

- A Go graph runtime for AI applications. One graph combines Go code, model calls, tools, and control flow. The caller supplies the model.
- A frame isolates one concurrent execution and keeps its own cargo, mailbox, and Promises. Mail posts a message to a chosen frame.
- A run can suspend and retry failed tasks according to policy. With a `Storer`, it can resume from a checkpoint.
- A nested graph is its own runtime and has its own RunId. A retained child run can be inspected and can receive mail by RunId.
- `objects` is a public package. `Message`, `Part`, `ToolCall`, and `Usage` have JSON field names.
- `sillo.NewAgent` is a ready-made sample agent graph. It is not part of the `v0.1` stability promise.
- `v0.1` keeps `Launch`, frame, mail, checkpoints, and RunId stable. A later `v0.1.x` release will not change their meaning.
- The license is MIT. Go 1.25 or later is required.
