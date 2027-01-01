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

const opencodeEvent = "opencode"

// OpenCode 用本机 opencode run 完成一次任务。成功时返回这次任务的 result。format 为 json 时还有 sessionId。失败时节点失败。
// OpenCode completes one task with the local opencode run. On success it returns that task's result. When format is json it also returns sessionId. A failed task fails the node.
//
// task、dir、format、model、agent、continue、session、fork、worktree、worktreeName、file、title、archived、thinking、auto 和 eventName 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。合并后 task 仍然是空白就失败。
// task, dir, format, model, agent, continue, session, fork, worktree, worktreeName, file, title, archived, thinking, auto, and eventName are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A merged task that is still blank fails.
//
// task 是交给 opencode run 的消息。合并后仍然空白就失败。
// task is the message passed to opencode run. A merged value that is still blank fails.
//
// format 只能是 default 或 json。空白和 default 都不传 --format，CLI 使用 default。json 加上 --format json，stdout 变成一行一个 JSON 事件，并决定成功时 result 的格式。
// format must be default or json. A blank value and default both omit --format, and the CLI uses default. json adds --format json, stdout is one JSON event per line, and this selects the format of result on success.
//
// model 是 --model 的值，形式是 provider/model#variant。去掉空白后为空则不传。agent 是 --agent 的值，去掉空白后为空则不传。节点不检查这两个值，CLI 拒绝时这次任务失败。
// model is the value of --model, in the form provider/model#variant. A blank value omits the flag. agent is the value of --agent. A blank value omits the flag. The node does not check either value. A value the CLI rejects fails the task.
//
// continue 为 true 时加上 --continue，接当前目录最近一次会话。session 是 --session 的会话 id，去掉空白后为空则不传。两者都设置则失败，因为 CLI 会使用 session 并忽略 continue。都没有则开始新会话。
// When continue is true, --continue is added and the latest session in the current directory is continued. session is the session id for --session. A blank value omits the flag. Setting both fails, because the CLI uses session and ignores continue. Setting neither starts a new session.
//
// fork 为 true 时加上 --fork，先复制要接上的会话再继续。它必须和 continue 或 session 一起设置，否则失败。
// When fork is true, --fork is added. The selected session is copied and the copy is continued. It must be set with continue or session, or the node fails.
//
// worktree 为 true 时加上 --worktree，在一个新的 git worktree 里开始新会话。worktreeName 去掉空白后不为空时改为 --worktree=名字。worktree 不能和 continue 或 session 一起设置。
// When worktree is true, --worktree is added and a new session starts in a new git worktree. A non-blank worktreeName uses --worktree=name instead. worktree cannot be combined with continue or session.
//
// file 是附在消息上的路径。去掉空白项后，每一项单独传一个 --file。没有剩余项就不传。路径由 CLI 按启动目录解释。
// file lists paths attached to the message. Blank paths are dropped, and each remaining path is one --file. No remaining paths omits the flag. The CLI resolves a path against the start directory.
//
// title 是 --title 的值。去掉空白后为空则不传。archived 为 true 时加上 --archived，让新建的会话不出现在会话列表里。thinking 为 true 时加上 --thinking，输出里包含推理块。auto 为 true 时加上 --auto，自动批准没有被明确拒绝的权限。false 都不传。
// title is the value of --title. A blank value omits the flag. When archived is true, --archived is added so a new session stays out of the session list. When thinking is true, --thinking is added and reasoning blocks are included. When auto is true, --auto is added and permissions that are not explicitly denied are approved. false omits the flag.
//
// eventName 是 format 为 json 时每一行使用的事件名。去掉空白后为空则用 opencode。它不传给 opencode。
// eventName is the event name used for each line when format is json. A blank value uses opencode. It is not passed to opencode.
//
// format 为 default 时用退出码判断任务。退出码是 0 时，result 是 stdout 去掉末尾换行后的文本，sessionId 为空。这段文本是 CLI 打出的过程，不只是最后一句回答。退出码不是 0 时节点失败，错误文本优先用 stderr，其次 stdout。format 为 json 时，退出码不是 0，或事件 type 为 error，节点失败。错误文本优先用 error.message。成功时 result 是 JSON 对象 {"type":"text","sessionID":会话,"text":拼成的文本}。text 是最后一条 tool_use 之后的 text 按顺序拼成的文本。part.text 是每次新增的片段。没有 tool_use 时拼全部 text。reasoning 不拼进去。sessionId 是最后一条非空的 sessionID。拼完是空的则失败。找不到 opencode、启动失败和取消也失败。
// When format is default, the exit code judges the task. When the code is 0, result is stdout without trailing newlines and sessionId is empty. That text is what the CLI prints, not only the final answer. A non-zero code fails the node. The error text uses stderr, then stdout. When format is json, a non-zero exit, or an event whose type is error, fails the node. The error text prefers error.message. On success, result is the JSON object {"type":"text","sessionID":session,"text":joined}. Its text is the text after the last tool_use, made by joining part.text from each text event in order. part.text is the fragment added by that event. When there is no tool_use, every text event is included. reasoning is not included. sessionId is the last non-empty sessionID. An empty join fails. A missing opencode, a failed start, and cancellation also fail.
//
// format 为 json 且节点在 runtime 里执行时，stdout 的每一行去掉行尾换行后，用 eventName 原样发出，数据字段是 line，不解析。runtime 实际事件名是 __CUSTOM__ 加上这个名字。没有 runtime 时不发事件。这些行不作为节点输出。这些 text 行也在事件里。
// When format is json and the node runs inside the runtime, each stdout line is emitted as-is under eventName, without its trailing newline and without parsing. The data field is line. The runtime event name is __CUSTOM__ followed by that name. Without a runtime, no event is emitted. Those lines are not a node output. The text lines are among the events.
//
// dir 是启动目录，也是进程的工作目录。OpenCode 的位置参数 directory 不传；省略时 CLI 使用进程工作目录。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory and the process working directory. OpenCode's positional directory argument is not passed; when it is omitted the CLI uses the process working directory. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// 调用方启动的是这个 opencode。取消和 timeout 使用 task context。这个 opencode 结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和这些字段；恢复后重新执行。命令以当前用户权限运行，不是 sandbox。PATH 里需要有 opencode。
// The caller starts this opencode. Cancel and timeout use the task context. When this opencode exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and these fields. Resume runs the node again. The command runs as the current user. This is not a sandbox. opencode must be on PATH.
type OpenCode struct {
	Task         string   `json:"task,omitempty"`
	Dir          string   `json:"dir,omitempty"`
	Format       string   `json:"format,omitempty"`
	Model        string   `json:"model,omitempty"`
	Agent        string   `json:"agent,omitempty"`
	Continue     bool     `json:"continue,omitempty"`
	Session      string   `json:"session,omitempty"`
	Fork         bool     `json:"fork,omitempty"`
	Worktree     bool     `json:"worktree,omitempty"`
	WorktreeName string   `json:"worktreeName,omitempty"`
	File         []string `json:"file,omitempty"`
	Title        string   `json:"title,omitempty"`
	Archived     bool     `json:"archived,omitempty"`
	Thinking     bool     `json:"thinking,omitempty"`
	Auto         bool     `json:"auto,omitempty"`
	EventName    string   `json:"eventName,omitempty"`
}

func (node OpenCode) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"task":         objects.NewValue(node.Task),
		"dir":          objects.NewValue(node.Dir),
		"format":       objects.NewValue(node.Format),
		"model":        objects.NewValue(node.Model),
		"agent":        objects.NewValue(node.Agent),
		"continue":     objects.NewValue(node.Continue),
		"session":      objects.NewValue(node.Session),
		"fork":         objects.NewValue(node.Fork),
		"worktree":     objects.NewValue(node.Worktree),
		"worktreeName": objects.NewValue(node.WorktreeName),
		"file":         objects.NewValue(node.File),
		"title":        objects.NewValue(node.Title),
		"archived":     objects.NewValue(node.Archived),
		"thinking":     objects.NewValue(node.Thinking),
		"auto":         objects.NewValue(node.Auto),
		"eventName":    objects.NewValue(node.EventName),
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
	if cont && session != "" {
		return nil, fmt.Errorf("continue and session are both set")
	}
	fork, err := validation.RequireInputType[bool](input, "fork", "boolean")
	if err != nil {
		return nil, err
	}
	if fork && !cont && session == "" {
		return nil, fmt.Errorf("fork requires continue or session")
	}
	worktree, err := validation.RequireInputType[bool](input, "worktree", "boolean")
	if err != nil {
		return nil, err
	}
	worktreeName, err := validation.RequireInputType[string](input, "worktreeName", "string")
	if err != nil {
		return nil, err
	}
	worktreeName = strings.TrimSpace(worktreeName)
	if (worktree || worktreeName != "") && (cont || session != "") {
		return nil, fmt.Errorf("worktree cannot be combined with continue or session")
	}
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	dir, err = local.StartDir(dir)
	if err != nil {
		return nil, err
	}
	format, err := validation.RequireInputType[string](input, "format", "string")
	if err != nil {
		return nil, err
	}
	format = strings.TrimSpace(format)
	switch format {
	case "", "default", "json":
	default:
		return nil, fmt.Errorf("format must be default or json")
	}
	model, err := validation.RequireInputType[string](input, "model", "string")
	if err != nil {
		return nil, err
	}
	agent, err := validation.RequireInputType[string](input, "agent", "string")
	if err != nil {
		return nil, err
	}
	files, err := validation.RequireInputType[[]string](input, "file", "array<string>")
	if err != nil {
		return nil, err
	}
	title, err := validation.RequireInputType[string](input, "title", "string")
	if err != nil {
		return nil, err
	}
	archived, err := validation.RequireInputType[bool](input, "archived", "boolean")
	if err != nil {
		return nil, err
	}
	thinking, err := validation.RequireInputType[bool](input, "thinking", "boolean")
	if err != nil {
		return nil, err
	}
	auto, err := validation.RequireInputType[bool](input, "auto", "boolean")
	if err != nil {
		return nil, err
	}
	eventName, err := validation.RequireInputType[string](input, "eventName", "string")
	if err != nil {
		return nil, err
	}
	eventName = strings.TrimSpace(eventName)
	if eventName == "" {
		eventName = opencodeEvent
	}
	var emit func(string)
	if format == "json" {
		if sp := graph.GetSpirit(ctx); sp != nil {
			emit = func(line string) {
				sp.EmitEvent(eventName, map[string]*objects.Value{
					"line": objects.NewValue(line),
				})
			}
		}
	}
	stdout, stderr, code, err := local.Command(ctx, opencodeArgs(task, format, strings.TrimSpace(model), strings.TrimSpace(agent), session, worktreeName, strings.TrimSpace(title), files, cont, fork, worktree, archived, thinking, auto), dir, emit)
	if err != nil {
		if err.Error() == `interpreter "opencode" not found` {
			return nil, fmt.Errorf("opencode not found")
		}
		return nil, err
	}
	result, sessionID, err := opencodeOutcome(format, stdout, stderr, code)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"result":    objects.NewValue(result),
		"sessionId": objects.NewValue(sessionID),
	}, nil
}

func opencodeArgs(task, format, model, agent, session, worktreeName, title string, files []string, cont, fork, worktree, archived, thinking, auto bool) []string {
	args := []string{"opencode", "run"}
	if format == "json" {
		args = append(args, "--format", "json")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if agent != "" {
		args = append(args, "--agent", agent)
	}
	if cont {
		args = append(args, "--continue")
	}
	if session != "" {
		args = append(args, "--session", session)
	}
	if fork {
		args = append(args, "--fork")
	}
	if worktreeName != "" {
		args = append(args, "--worktree="+worktreeName)
	} else if worktree {
		args = append(args, "--worktree")
	}
	if auto {
		args = append(args, "--auto")
	}
	if archived {
		args = append(args, "--archived")
	}
	if thinking {
		args = append(args, "--thinking")
	}
	if title != "" {
		args = append(args, "--title", title)
	}
	for _, path := range files {
		path = strings.TrimSpace(path)
		if path != "" {
			args = append(args, "--file", path)
		}
	}
	args = append(args, task)
	return args
}

type opencodeEventLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Part      struct {
		Text string `json:"text"`
	} `json:"part"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func opencodeOutcome(format, stdout, stderr string, code int) (string, string, error) {
	text := strings.TrimRight(stdout, "\r\n")
	if format != "json" {
		if code != 0 {
			return "", "", fmt.Errorf("opencode task failed: %s", opencodeFailText(text, stderr, code))
		}
		return text, "", nil
	}
	var answer strings.Builder
	var sessionID, failed string
	for _, line := range strings.Split(stdout, "\n") {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		var event opencodeEventLine
		if json.Unmarshal([]byte(raw), &event) != nil {
			continue
		}
		if event.SessionID != "" {
			sessionID = event.SessionID
		}
		switch event.Type {
		case "text":
			answer.WriteString(event.Part.Text)
		case "tool_use":
			answer.Reset()
		case "error":
			if event.Error.Message != "" {
				failed = event.Error.Message
			} else {
				failed = raw
			}
		}
	}
	if code != 0 || failed != "" {
		message := failed
		if message == "" {
			message = opencodeFailText(text, stderr, code)
		}
		return "", "", fmt.Errorf("opencode task failed: %s", message)
	}
	if answer.Len() == 0 {
		return "", "", fmt.Errorf("opencode result is missing")
	}
	encoded, err := json.Marshal(opencodeTextResult{Type: "text", SessionID: sessionID, Text: answer.String()})
	if err != nil {
		return "", "", err
	}
	return string(encoded), sessionID, nil
}

type opencodeTextResult struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionID"`
	Text      string `json:"text"`
}

func opencodeFailText(stdout, stderr string, code int) string {
	if text := strings.TrimSpace(stderr); text != "" {
		return text
	}
	if text := strings.TrimSpace(stdout); text != "" {
		return text
	}
	return fmt.Sprintf("exit %d", code)
}
