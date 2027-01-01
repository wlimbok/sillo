# Changelog

## 0.1.6 - 2027-01-02

- 图节点的 `graph` 就是那张图，`component` 就是那个组件。目录只登记 actor、router 和 resource。LLM 是唯一的 IR resource，不再读取 Launch 的 slot。
- WebFetch 和 TavilySearch 一样是工具，也是 actor。AskUserQuestions 仍然会暂停。ContextCompactor 至少保留最新的估算 token，摘要写入一条 system 消息。原来的组件图移到 `example`。
- 增加 Claude、Codex、OpenCode 和 Pi。每个节点按该命令的非交互参数完成一个任务，结果的文本格式跟随所选输出格式。
- `LLMCaller` 可以设置 `thinking`。空字符串不传。Anthropic 写入 `output_config.effort`，OpenAI Responses 写入 `reasoning.effort`，Chat Completions 写入 `reasoning_effort`。
- 节点执行时间不设置或为 0 时不限时，不再默认 5 分钟。正值小于 30 秒时按 30 秒。节点策略 `maxDuration` 可以替换这次运行的时间，`0s` 表示这个节点不限时。Graph 节点不占用这档时间。

## 0.1.6 - 2027-01-02

- A graph node's `graph` is the graph, and `component` is the component. The catalog registers only actors, routers, and resources. LLM is the only IR resource, and it no longer reads the Launch slot.
- WebFetch is a tool and an actor, like TavilySearch. AskUserQuestions still suspends. ContextCompactor keeps at least the latest estimated tokens and writes the summary as a system message. The old component graphs moved to `example`.
- Claude, Codex, OpenCode, and Pi are added. Each node runs that command's non-interactive task, and the result text follows the selected output format.
- `LLMCaller` accepts `thinking`. An empty string is omitted. Anthropic sends `output_config.effort`, OpenAI Responses sends `reasoning.effort`, and Chat Completions sends `reasoning_effort`.
- An unset or zero node execution time has no limit. It no longer defaults to 5 minutes. A positive value below 30 seconds runs as 30 seconds. A node policy `maxDuration` replaces the run time, and `0s` means that node has no limit. A Graph node does not consume this time.

## 0.1.5 - 2026-12-31

- `AcquireMutex` 和 `ReleaseMutex` 的配置字段 `key` 使用 JSON 名 `key`。
- 画图规范 `drawing.md` 不再放在这个仓库。

## 0.1.5 - 2026-12-31

- The `key` config field of `AcquireMutex` and `ReleaseMutex` uses the JSON name `key`.
- The drawing spec `drawing.md` is no longer in this repository.

## 0.1.4 - 2026-12-29

- `storer.File` 的检查点正文是 `checkpoints/<checkpointId>`。每个线程还留着的检查点是一个文件 `threads/<graphId>/<threadId>`，每一行是 `<checkpointId> <RunId>`。空的 `graphId` 或 `threadId` 这一段是 `-`。不读取 0.1.3 的旧目录。
- 同一 `graphId` 和 `threadId` 只留最近若干份时，先换上名单，再删超出的正文，并返回不再出现的 `RunId`。
- 名单这一行没写完时，截回或换回写入前的内容，并删掉刚换上的正文。这一行写完后，关闭文件失败也算这次写入成功。
- 文件存储接受空的 `threadId`。
- IR JSON 忽略未列出的字段。

## 0.1.4 - 2026-12-29

- `storer.File` stores each checkpoint body at `checkpoints/<checkpointId>`. One thread keeps its remaining checkpoints in the file `threads/<graphId>/<threadId>`, one `<checkpointId> <RunId>` line each. An empty `graphId` or `threadId` segment is `-`. Trees written by 0.1.3 are not read.
- Keeping the newest checkpoints of one `graphId` and `threadId` replaces the list first, then deletes the extra bodies, and returns `RunId`s that no longer appear.
- A list line that was not fully written is truncated or replaced with the previous contents, and the new body is removed. After the line is fully written, a close failure still counts as success.
- The file store accepts an empty `threadId`.
- IR JSON ignores fields that are not listed.

## 0.1.3 - 2026-12-28

- `storer.File` 把整份 Checkpoint 写在本地目录。空的 `graphId` 或 `threadId` 这一层目录名是 `-`，记录里的字段仍是空字符串。同一 `graphId` 和 `threadId` 可以按写入顺序只留最近若干份。
- IR 的 component 可以写 `inline`。正文是 `IslandSpec`，有 `root`、`nodes`，以及可选的 `asyncBook`。`id` 和 `inline` 必须且只能有一个，`inline` 不接受 `config`。
- 组件可以再包含组件。展开后 root 占用组件名，其余节点加上前缀。组件里的 `Invoke` 仍使用原来的节点名。

## 0.1.3 - 2026-12-28

- `storer.File` stores a complete Checkpoint in a local directory. An empty `graphId` or `threadId` uses the directory name `-`, while the stored field stays empty. One `graphId` and `threadId` can keep only the newest checkpoints in write order.
- A component in IR can use `inline`. The body is an `IslandSpec` with `root`, `nodes`, and optional `asyncBook`. Exactly one of `id` and `inline` is set, and `inline` does not accept `config`.
- A component can contain another component. After expansion, the root takes the component name and the other nodes get a prefix. `Invoke` inside a component still uses the original node names.

## 0.1.2 - 2026-12-25

- `IdleEvent` 的 `Data` 按 frame id 索引，值是这个 frame 正在等的 mail type。同一个 frame 里重复的 type 只留一次。
- `SuspendEvent` 里每个 task 带 `resume`。`input` 表示这次用 `ResumeInput`，`mails` 表示用 `ResumeMails`。
- `NewStreamEmitter` 增加事件名参数。空字符串仍然使用 `message`。`LLMCaller` 可以用 `eventName` 指定这个名字。
- README 先给出一个不调用模型的 Go 节点，再接上模型调用。

## 0.1.2 - 2026-12-25

- `IdleEvent` `Data` is keyed by frame id. The value is the mail types that frame is waiting for. Duplicate types in one frame are kept once.
- Each task in `SuspendEvent` carries `resume`. `input` means this resume uses `ResumeInput`. `mails` means `ResumeMails`.
- `NewStreamEmitter` takes the event name. An empty string still uses `message`. `LLMCaller` can set that name with `eventName`.
- The README starts with one Go node that does not call a model, then adds a model call.

## 0.1.1 - 2026-12-23

- 推送和拉取请求会跑 `go test ./...`。
- README 增加了不调用模型的重试和恢复示例，并说明事件流。示例会打印每一次事件。

## 0.1.1 - 2026-12-23

- Pushes and pull requests run `go test ./...`.
- The README adds a retry and resume example that does not call a model, and explains the event stream. The samples print every event.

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
