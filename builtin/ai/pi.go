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

const piEvent = "pi"

// Pi 用本机 pi 完成一次任务。成功时返回这次任务的 result。mode 为 json 时还有 sessionId。失败时节点失败。
// Pi completes one task with the local pi. On success it returns that task's result. When mode is json it also returns sessionId. A failed task fails the node.
//
// task、dir、mode、model、provider、thinking、continue、session、sessionId、fork、noSession、tools、appendSystemPrompt、file 和 eventName 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。合并后 task 仍然是空白就失败。
// task, dir, mode, model, provider, thinking, continue, session, sessionId, fork, noSession, tools, appendSystemPrompt, file, and eventName are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A merged task that is still blank fails.
//
// task 是交给 pi 的提示。合并后仍然空白就失败。它写在 -- 后面，所以以 - 开头也不会被当成参数。
// task is the prompt passed to pi. A merged value that is still blank fails. It is placed after --, so a prompt that starts with - is not read as a flag.
//
// mode 只能是 text 或 json。空白和 text 都用 -p，CLI 把最后的助手文本打到 stdout 后退出。json 用 --mode json，不传 -p，stdout 变成一行一个 JSON 事件，并决定成功时 result 的格式。
// mode must be text or json. A blank value and text both use -p. The CLI writes the final assistant text to stdout and exits. json uses --mode json, does not pass -p, stdout is one JSON event per line, and this selects the format of result on success.
//
// model 是 --model 的值。去掉空白后为空则不传。provider 是 --provider 的值，用来限定 model 的查找范围。provider 不为空而 model 为空则失败。thinking 是 --thinking 的值，可取 off、minimal、low、medium、high、xhigh、max。去掉空白后为空则不传。节点不检查 model 和 thinking，CLI 拒绝时这次任务失败。
// model is the value of --model. A blank value omits the flag. provider is the value of --provider and restricts model lookup. A provider without a model fails. thinking is the value of --thinking. The values are off, minimal, low, medium, high, xhigh, and max. A blank value omits the flag. The node does not check model or thinking. A value the CLI rejects fails the task.
//
// continue、session、sessionId、fork 和 noSession 都是在选择会话，只能设置一个。continue 为 true 时加上 --continue，接当前目录最近一次会话。session 是 --session 的路径或 id。sessionId 是 --session-id 的 id，当前目录没有这个会话就创建。fork 是 --fork 的路径或 id，复制出会话后在当前目录继续。noSession 为 true 时加上 --no-session，会话只留在内存里。都没有则开始新会话。不传 --resume，因为它会打开选择界面。
// continue, session, sessionId, fork, and noSession each choose a session, and only one may be set. When continue is true, --continue is added and the most recent session in the current directory is continued. session is the path or id for --session. sessionId is the id for --session-id; the CLI creates it in the current directory when it does not exist. fork is the path or id for --fork; the session is copied and continued in the current directory. When noSession is true, --no-session is added and the session stays in memory. Setting none starts a new session. --resume is not passed, because it opens a selector.
//
// tools 是 --tools 的值，原样传递。去掉空白后为空则不传。appendSystemPrompt 的每一项去掉空白后，单独传一个 --append-system-prompt。没有剩余项就不传。file 是放进第一条提示的路径，每一项变成一个 @路径。已经以 @ 开头的不再加。没有剩余项就不传。
// tools is the value of --tools and is passed as given. A blank value omits the flag. Each non-blank appendSystemPrompt item is one --append-system-prompt. No remaining items omits the flag. file lists paths included in the first prompt. Each item becomes one @path. A path that already starts with @ is not prefixed again. No remaining paths omits them.
//
// eventName 是 mode 为 json 时每一行使用的事件名。去掉空白后为空则用 pi。它不传给 pi。
// eventName is the event name used for each line when mode is json. A blank value uses pi. It is not passed to pi.
//
// mode 为 text 时用退出码判断任务。退出码是 0 时，result 是 stdout 去掉末尾换行后的文本，sessionId 为空。退出码不是 0 时节点失败，错误文本优先用 stderr，其次 stdout。mode 为 json 时，退出码不是 0，或事件 type 为 error 或 extension_error，节点失败。错误文本优先用 error 字段。成功时 result 是最后一条 message.role 为 assistant 的 message_end 原文，sessionId 是 session 事件的 id。没有这条消息则失败。找不到 pi、启动失败和取消也失败。
// When mode is text, the exit code judges the task. When the code is 0, result is stdout without trailing newlines and sessionId is empty. A non-zero code fails the node. The error text uses stderr, then stdout. When mode is json, a non-zero exit, or an event whose type is error or extension_error, fails the node. The error text prefers the error field. On success, result is the raw last message_end line whose message.role is assistant, and sessionId is id from the session event. A missing message fails. A missing pi, a failed start, and cancellation also fail.
//
// mode 为 json 且节点在 runtime 里执行时，stdout 的每一行去掉行尾换行后，用 eventName 原样发出，数据字段是 line，不解析。runtime 实际事件名是 __CUSTOM__ 加上这个名字。没有 runtime 时不发事件。这些行不作为节点输出。最后那条 message_end 也在事件里。
// When mode is json and the node runs inside the runtime, each stdout line is emitted as-is under eventName, without its trailing newline and without parsing. The data field is line. The runtime event name is __CUSTOM__ followed by that name. Without a runtime, no event is emitted. Those lines are not a node output. The final message_end line is one of the events.
//
// dir 是启动目录，也是进程的工作目录。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory and the process working directory. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// 调用方启动的是这个 pi。取消和 timeout 使用 task context。这个 pi 结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和这些字段；恢复后重新执行。命令以当前用户权限运行，不是 sandbox。PATH 里需要有 pi。
// The caller starts this pi. Cancel and timeout use the task context. When this pi exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and these fields. Resume runs the node again. The command runs as the current user. This is not a sandbox. pi must be on PATH.
type Pi struct {
	Task               string   `json:"task,omitempty"`
	Dir                string   `json:"dir,omitempty"`
	Mode               string   `json:"mode,omitempty"`
	Model              string   `json:"model,omitempty"`
	Provider           string   `json:"provider,omitempty"`
	Thinking           string   `json:"thinking,omitempty"`
	Continue           bool     `json:"continue,omitempty"`
	Session            string   `json:"session,omitempty"`
	SessionID          string   `json:"sessionId,omitempty"`
	Fork               string   `json:"fork,omitempty"`
	NoSession          bool     `json:"noSession,omitempty"`
	Tools              string   `json:"tools,omitempty"`
	AppendSystemPrompt []string `json:"appendSystemPrompt,omitempty"`
	File               []string `json:"file,omitempty"`
	EventName          string   `json:"eventName,omitempty"`
}

func (node Pi) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"task":               objects.NewValue(node.Task),
		"dir":                objects.NewValue(node.Dir),
		"mode":               objects.NewValue(node.Mode),
		"model":              objects.NewValue(node.Model),
		"provider":           objects.NewValue(node.Provider),
		"thinking":           objects.NewValue(node.Thinking),
		"continue":           objects.NewValue(node.Continue),
		"session":            objects.NewValue(node.Session),
		"sessionId":          objects.NewValue(node.SessionID),
		"fork":               objects.NewValue(node.Fork),
		"noSession":          objects.NewValue(node.NoSession),
		"tools":              objects.NewValue(node.Tools),
		"appendSystemPrompt": objects.NewValue(node.AppendSystemPrompt),
		"file":               objects.NewValue(node.File),
		"eventName":          objects.NewValue(node.EventName),
	})
	task, err := validation.RequireNonBlankStringInput(input, "task")
	if err != nil {
		return nil, err
	}
	cont, err := validation.RequireInputType[bool](input, "continue", "boolean")
	if err != nil {
		return nil, err
	}
	session, err := validation.RequireInputType[string](input, "session", "string")
	if err != nil {
		return nil, err
	}
	session = strings.TrimSpace(session)
	sessionID, err := validation.RequireInputType[string](input, "sessionId", "string")
	if err != nil {
		return nil, err
	}
	sessionID = strings.TrimSpace(sessionID)
	fork, err := validation.RequireInputType[string](input, "fork", "string")
	if err != nil {
		return nil, err
	}
	fork = strings.TrimSpace(fork)
	noSession, err := validation.RequireInputType[bool](input, "noSession", "boolean")
	if err != nil {
		return nil, err
	}
	selected := 0
	if cont {
		selected++
	}
	if session != "" {
		selected++
	}
	if sessionID != "" {
		selected++
	}
	if fork != "" {
		selected++
	}
	if noSession {
		selected++
	}
	if selected > 1 {
		return nil, fmt.Errorf("continue, session, sessionId, fork, and noSession cannot be combined")
	}
	model, err := validation.RequireInputType[string](input, "model", "string")
	if err != nil {
		return nil, err
	}
	model = strings.TrimSpace(model)
	provider, err := validation.RequireInputType[string](input, "provider", "string")
	if err != nil {
		return nil, err
	}
	provider = strings.TrimSpace(provider)
	if provider != "" && model == "" {
		return nil, fmt.Errorf("provider requires model")
	}
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	dir, err = local.StartDir(dir)
	if err != nil {
		return nil, err
	}
	mode, err := validation.RequireInputType[string](input, "mode", "string")
	if err != nil {
		return nil, err
	}
	mode = strings.TrimSpace(mode)
	switch mode {
	case "", "text", "json":
	default:
		return nil, fmt.Errorf("mode must be text or json")
	}
	thinking, err := validation.RequireInputType[string](input, "thinking", "string")
	if err != nil {
		return nil, err
	}
	tools, err := validation.RequireInputType[string](input, "tools", "string")
	if err != nil {
		return nil, err
	}
	prompts, err := validation.RequireInputType[[]string](input, "appendSystemPrompt", "array<string>")
	if err != nil {
		return nil, err
	}
	files, err := validation.RequireInputType[[]string](input, "file", "array<string>")
	if err != nil {
		return nil, err
	}
	eventName, err := validation.RequireInputType[string](input, "eventName", "string")
	if err != nil {
		return nil, err
	}
	eventName = strings.TrimSpace(eventName)
	if eventName == "" {
		eventName = piEvent
	}
	var emit func(string)
	if mode == "json" {
		if sp := graph.GetSpirit(ctx); sp != nil {
			emit = func(line string) {
				sp.EmitEvent(eventName, map[string]*objects.Value{
					"line": objects.NewValue(line),
				})
			}
		}
	}
	stdout, stderr, code, err := local.Command(ctx, piArgs(task, mode, model, provider, strings.TrimSpace(thinking), session, sessionID, fork, strings.TrimSpace(tools), prompts, files, cont, noSession), dir, emit)
	if err != nil {
		if err.Error() == `interpreter "pi" not found` {
			return nil, fmt.Errorf("pi not found")
		}
		return nil, err
	}
	result, foundSession, err := piOutcome(mode, stdout, stderr, code)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"result":    objects.NewValue(result),
		"sessionId": objects.NewValue(foundSession),
	}, nil
}

func piArgs(task, mode, model, provider, thinking, session, sessionID, fork, tools string, prompts, files []string, cont, noSession bool) []string {
	args := []string{"pi"}
	if mode == "json" {
		args = append(args, "--mode", "json")
	} else {
		args = append(args, "-p")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if provider != "" {
		args = append(args, "--provider", provider)
	}
	if thinking != "" {
		args = append(args, "--thinking", thinking)
	}
	if cont {
		args = append(args, "--continue")
	}
	if session != "" {
		args = append(args, "--session", session)
	}
	if sessionID != "" {
		args = append(args, "--session-id", sessionID)
	}
	if fork != "" {
		args = append(args, "--fork", fork)
	}
	if noSession {
		args = append(args, "--no-session")
	}
	if tools != "" {
		args = append(args, "--tools", tools)
	}
	for _, prompt := range prompts {
		prompt = strings.TrimSpace(prompt)
		if prompt != "" {
			args = append(args, "--append-system-prompt", prompt)
		}
	}
	for _, path := range files {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		if !strings.HasPrefix(path, "@") {
			path = "@" + path
		}
		args = append(args, path)
	}
	args = append(args, "--", task)
	return args
}

type piEventLine struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Message struct {
		Role string `json:"role"`
	} `json:"message"`
	Error json.RawMessage `json:"error"`
}

func piOutcome(mode, stdout, stderr string, code int) (string, string, error) {
	text := strings.TrimRight(stdout, "\r\n")
	if mode != "json" {
		if code != 0 {
			return "", "", fmt.Errorf("pi task failed: %s", piFailText(text, stderr, code))
		}
		return text, "", nil
	}
	var lastAnswer, sessionID, failed string
	for _, line := range strings.Split(stdout, "\n") {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		var event piEventLine
		if json.Unmarshal([]byte(raw), &event) != nil {
			continue
		}
		switch event.Type {
		case "session":
			if event.ID != "" {
				sessionID = event.ID
			}
		case "message_end":
			if event.Message.Role == "assistant" {
				lastAnswer = raw
			}
		case "error", "extension_error":
			var message string
			if json.Unmarshal(event.Error, &message) == nil && message != "" {
				failed = message
			} else if len(event.Error) > 0 && string(event.Error) != "null" {
				failed = string(event.Error)
			} else {
				failed = raw
			}
		}
	}
	if code != 0 || failed != "" {
		message := failed
		if message == "" {
			message = piFailText(text, stderr, code)
		}
		return "", "", fmt.Errorf("pi task failed: %s", message)
	}
	if lastAnswer == "" {
		return "", "", fmt.Errorf("pi result is missing")
	}
	return lastAnswer, sessionID, nil
}

func piFailText(stdout, stderr string, code int) string {
	if text := strings.TrimSpace(stderr); text != "" {
		return text
	}
	if text := strings.TrimSpace(stdout); text != "" {
		return text
	}
	return fmt.Sprintf("exit %d", code)
}
