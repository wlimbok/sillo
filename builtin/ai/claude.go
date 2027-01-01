package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/local"
	"github.com/wlimbok/sillo/objects"
)

const claudeEvent = "claude"

// Claude 用本机 claude -p 完成一次任务。成功时返回这次任务的 result，json 和 stream-json 还有 sessionId。失败时节点失败。
// Claude completes one task with the local claude -p. On success it returns that task's result, plus sessionId for json and stream-json. A failed task fails the node.
//
// task、dir、outputFormat、includePartialMessages、allowedTools、permissionMode、resume、continue 和 eventName 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。合并后 task 仍然是空白就失败。
// task, dir, outputFormat, includePartialMessages, allowedTools, permissionMode, resume, continue, and eventName are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A merged task that is still blank fails.
//
// task 是交给 claude -p 的任务提示。合并后仍然空白就失败。
// task is the prompt passed to claude -p. A merged value that is still blank fails.
//
// outputFormat 是 --output-format，只能是 text、json 或 stream-json。空白则不传，CLI 自己用 text。它同时决定成功时 result 的格式。
// outputFormat is --output-format. It must be text, json, or stream-json. A blank value omits the flag, and the CLI uses text. It also selects the format of result on success.
//
// includePartialMessages 为 true 时加上 --verbose 和 --include-partial-messages，让 stream-json 在一条消息完成前也输出增量。outputFormat 必须是 stream-json，否则失败。
// When includePartialMessages is true, --verbose and --include-partial-messages are added, so stream-json also emits increments before a message is finished. outputFormat must be stream-json or the node fails.
//
// allowedTools 是允许 Claude 不经批准直接使用的工具名。去掉空白项后用逗号拼成一个 --allowedTools。没有剩余项就不传。
// allowedTools lists tool names Claude may use without a prompt. Blank names are dropped and the rest are joined with commas into one --allowedTools value. No remaining names omits the flag.
//
// permissionMode 是 --permission-mode 的值。去掉空白后为空则不传，claude -p 使用 default。可取 default、acceptEdits、plan、auto、dontAsk、bypassPermissions。default 的别名是 manual：工作目录里的读取和少数动作自动通过，改文件、执行命令和访问网络仍要批准。acceptEdits 自动通过读取、编辑，以及 mkdir、touch、mv、cp 这类范围内的文件系统命令。plan 可以读，探索命令由分类器决定，改动先被挡住。auto 平时不再询问，分类器拦住它认为有风险的动作。dontAsk 只放行本来不用问的动作和已经允许的工具，其余拒绝。bypassPermissions 几乎所有工具调用直接执行。节点不检查这个值，CLI 拒绝时这次任务失败。
// permissionMode is the value of --permission-mode. A blank value omits the flag, and claude -p uses default. The values are default, acceptEdits, plan, auto, dontAsk, and bypassPermissions. default's alias is manual: reads inside the working directories and a few actions pass, while edits, commands, and network use still need approval. acceptEdits also passes edits and in-scope filesystem commands such as mkdir, touch, mv, and cp. plan allows reads, lets the classifier judge explored commands, and blocks edits until a plan is approved. auto skips routine prompts and the classifier blocks actions it judges risky. dontAsk allows only what would not prompt plus already allowed tools, and denies the rest. bypassPermissions runs almost every tool call immediately. The node does not check the value. A value the CLI rejects fails the task.
//
// resume 是要接上的会话 id，传给 --resume。去掉空白后为空则不传，表示新会话。continue 为 true 时改为 --continue，接当前目录最近一次会话，不需要会话 id。两者都设置则失败。都没有则开始新会话。
// resume is the session id to continue, passed to --resume. A blank value omits the flag and starts a new session. When continue is true, --continue is used instead and continues the most recent session in the current directory without a session id. Setting both fails. Setting neither starts a new session.
//
// eventName 是 stream-json 每一行使用的事件名。去掉空白后为空则用 claude。它不传给 claude。
// eventName is the event name used for each stream-json line. A blank value uses claude. It is not passed to claude.
//
// text 以退出码判断任务。退出码是 0 时，result 是 stdout 去掉末尾换行后的文本，sessionId 为空。退出码不是 0 时节点失败，错误文本优先用 stderr，其次 stdout。json 和 stream-json 用 is_error 和退出码判断任务。成功时 result 保留这个格式本身：json 是整份对象文本，stream-json 是最后一条 type 为 result 的那一行。sessionId 从这份 JSON 的 session_id 取出。没有这条消息，或 json 不是对象，节点失败。找不到 claude、启动失败和取消也失败。
// text judges the task by the exit code. When the code is 0, result is stdout without trailing newlines and sessionId is empty. A non-zero code fails the node. The error text uses stderr, then stdout. json and stream-json judge the task by is_error and the exit code. On success, result keeps that format: json is the whole object text, and stream-json is the last line whose type is result. sessionId is session_id from that JSON. A missing result message, or a json value that is not an object, fails the node. A missing claude, a failed start, and cancellation also fail.
//
// outputFormat 为 stream-json 且节点在 runtime 里执行时，stdout 的每一行去掉行尾换行后，用 eventName 原样发出，数据字段是 line，不解析。eventName 去掉空白后为空则用 claude。runtime 实际事件名是 __CUSTOM__ 加上这个名字。没有 runtime 时不发事件。这些行不作为节点输出。
// When outputFormat is stream-json and the node runs inside the runtime, each stdout line is emitted as-is under eventName, without its trailing newline and without parsing. The data field is line. A blank eventName uses claude. The runtime event name is __CUSTOM__ followed by that name. Without a runtime, no event is emitted. Those lines are not a node output.
//
// dir 是启动目录，也是 config 默认值。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory and is also a config default. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// 调用方启动的是这个 claude。取消和 timeout 使用 task context。这个 claude 结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和这些字段；恢复后重新执行。命令以当前用户权限运行，不是 sandbox。PATH 里需要有 claude。
// The caller starts this claude. Cancel and timeout use the task context. When this claude exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and these fields. Resume runs the node again. The command runs as the current user. This is not a sandbox. claude must be on PATH.
type Claude struct {
	Task                   string   `json:"task,omitempty"`
	Dir                    string   `json:"dir,omitempty"`
	OutputFormat           string   `json:"outputFormat,omitempty"`
	IncludePartialMessages bool     `json:"includePartialMessages,omitempty"`
	AllowedTools           []string `json:"allowedTools,omitempty"`
	PermissionMode         string   `json:"permissionMode,omitempty"`
	Resume                 string   `json:"resume,omitempty"`
	Continue               bool     `json:"continue,omitempty"`
	EventName              string   `json:"eventName,omitempty"`
}

func (node Claude) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"task":                   objects.NewValue(node.Task),
		"dir":                    objects.NewValue(node.Dir),
		"outputFormat":           objects.NewValue(node.OutputFormat),
		"includePartialMessages": objects.NewValue(node.IncludePartialMessages),
		"allowedTools":           objects.NewValue(node.AllowedTools),
		"permissionMode":         objects.NewValue(node.PermissionMode),
		"resume":                 objects.NewValue(node.Resume),
		"continue":               objects.NewValue(node.Continue),
		"eventName":              objects.NewValue(node.EventName),
	})
	task, err := validation.RequireNonBlankStringInput(input, "task")
	if err != nil {
		return nil, err
	}
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	dir, err = local.StartDir(dir)
	if err != nil {
		return nil, err
	}
	outputFormat, err := validation.RequireInputType[string](input, "outputFormat", "string")
	if err != nil {
		return nil, err
	}
	outputFormat = strings.TrimSpace(outputFormat)
	switch outputFormat {
	case "", "text", "json", "stream-json":
	default:
		return nil, fmt.Errorf("outputFormat must be text, json, or stream-json")
	}
	partial, err := validation.RequireInputType[bool](input, "includePartialMessages", "boolean")
	if err != nil {
		return nil, err
	}
	if partial && outputFormat != "stream-json" {
		return nil, fmt.Errorf("includePartialMessages requires outputFormat stream-json")
	}
	tools, err := validation.RequireInputType[[]string](input, "allowedTools", "array<string>")
	if err != nil {
		return nil, err
	}
	permissionMode, err := validation.RequireInputType[string](input, "permissionMode", "string")
	if err != nil {
		return nil, err
	}
	resume, err := validation.RequireInputType[string](input, "resume", "string")
	if err != nil {
		return nil, err
	}
	resume = strings.TrimSpace(resume)
	cont, err := validation.RequireInputType[bool](input, "continue", "boolean")
	if err != nil {
		return nil, err
	}
	if cont && resume != "" {
		return nil, fmt.Errorf("continue and resume are both set")
	}
	eventName, err := validation.RequireInputType[string](input, "eventName", "string")
	if err != nil {
		return nil, err
	}
	eventName = strings.TrimSpace(eventName)
	if eventName == "" {
		eventName = claudeEvent
	}
	var emit func(string)
	if outputFormat == "stream-json" {
		if sp := graph.GetSpirit(ctx); sp != nil {
			emit = func(line string) {
				sp.EmitEvent(eventName, map[string]*objects.Value{
					"line": objects.NewValue(line),
				})
			}
		}
	}
	stdout, stderr, code, err := local.Command(ctx, claudeArgs(task, outputFormat, strings.TrimSpace(permissionMode), resume, partial, cont, tools), dir, emit)
	if err != nil {
		if err.Error() == `interpreter "claude" not found` {
			return nil, fmt.Errorf("claude not found")
		}
		return nil, err
	}
	result, sessionID, err := claudeOutcome(outputFormat, stdout, stderr, code)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"result":    objects.NewValue(result),
		"sessionId": objects.NewValue(sessionID),
	}, nil
}

func claudeArgs(task, outputFormat, permissionMode, resume string, partial, cont bool, tools []string) []string {
	args := []string{"claude", "-p", task}
	if outputFormat != "" {
		args = append(args, "--output-format", outputFormat)
	}
	if partial {
		args = append(args, "--verbose", "--include-partial-messages")
	}
	kept := make([]string, 0, len(tools))
	for _, name := range tools {
		name = strings.TrimSpace(name)
		if name != "" {
			kept = append(kept, name)
		}
	}
	if len(kept) > 0 {
		args = append(args, "--allowedTools", strings.Join(kept, ","))
	}
	if permissionMode != "" {
		args = append(args, "--permission-mode", permissionMode)
	}
	if cont {
		args = append(args, "--continue")
	} else if resume != "" {
		args = append(args, "--resume", resume)
	}
	return args
}

type claudeResult struct {
	Type      string `json:"type"`
	Result    string `json:"result"`
	IsError   bool   `json:"is_error"`
	SessionID string `json:"session_id"`
}

func claudeOutcome(format, stdout, stderr string, code int) (string, string, error) {
	text := strings.TrimRight(stdout, "\r\n")
	switch format {
	case "", "text":
		if code != 0 {
			return "", "", fmt.Errorf("claude task failed: %s", claudeFailText(text, stderr, code))
		}
		return text, "", nil
	case "json":
		raw := strings.TrimSpace(stdout)
		var parsed claudeResult
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			return "", "", fmt.Errorf("claude result is not json: %w", err)
		}
		return finishClaude(raw, parsed, stderr, code)
	default:
		var lastRaw string
		var last claudeResult
		found := false
		for _, line := range strings.Split(stdout, "\n") {
			raw := strings.TrimSpace(line)
			if raw == "" {
				continue
			}
			var parsed claudeResult
			if json.Unmarshal([]byte(raw), &parsed) != nil || parsed.Type != "result" {
				continue
			}
			lastRaw = raw
			last = parsed
			found = true
		}
		if !found {
			if code != 0 {
				return "", "", fmt.Errorf("claude task failed: %s", claudeFailText(text, stderr, code))
			}
			return "", "", fmt.Errorf("claude result is missing")
		}
		return finishClaude(lastRaw, last, stderr, code)
	}
}

func finishClaude(raw string, parsed claudeResult, stderr string, code int) (string, string, error) {
	if parsed.IsError || code != 0 {
		message := strings.TrimSpace(parsed.Result)
		if !parsed.IsError || message == "" {
			message = claudeFailText(strings.TrimSpace(parsed.Result), stderr, code)
		}
		return "", "", fmt.Errorf("claude task failed: %s", message)
	}
	return raw, parsed.SessionID, nil
}

func claudeFailText(stdout, stderr string, code int) string {
	if text := strings.TrimSpace(stderr); text != "" {
		return text
	}
	if text := strings.TrimSpace(stdout); text != "" {
		return text
	}
	return fmt.Sprintf("exit %d", code)
}
