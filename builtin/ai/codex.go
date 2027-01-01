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

const codexEvent = "codex"

// Codex 用本机 codex exec 完成一次任务。成功时返回这次任务的 result。json 为 true 时还有 sessionId。失败时节点失败。
// Codex completes one task with the local codex exec. On success it returns that task's result. When json is true it also returns sessionId. A failed task fails the node.
//
// task、dir、json、sandbox、approveForMe、resume、resumeLast、skipGitRepoCheck、ephemeral 和 eventName 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。合并后 task 仍然是空白就失败。
// task, dir, json, sandbox, approveForMe, resume, resumeLast, skipGitRepoCheck, ephemeral, and eventName are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. A merged task that is still blank fails.
//
// task 是交给 codex exec 的任务提示。合并后仍然空白就失败。
// task is the prompt passed to codex exec. A merged value that is still blank fails.
//
// json 为 true 时加上 --json，stdout 变成一行一个 JSON 事件，并决定成功时 result 的格式。false 不传，CLI 只把最后的回复打到 stdout，过程在 stderr。
// When json is true, --json is added, stdout is one JSON event per line, and this selects the format of result on success. false omits the flag. The CLI then prints only the final reply on stdout and writes progress to stderr.
//
// sandbox 是 --sandbox 的值。去掉空白后为空则不传，CLI 使用 read-only。可取 read-only、workspace-write、danger-full-access。read-only 只读。workspace-write 允许在工作目录里改文件。danger-full-access 权限更宽，只适合隔离环境。节点不检查这个值，CLI 拒绝时这次任务失败。
// sandbox is the value of --sandbox. A blank value omits the flag, and the CLI uses read-only. The values are read-only, workspace-write, and danger-full-access. read-only does not write. workspace-write allows edits in the working directory. danger-full-access is broader and is for an isolated runner. The node does not check the value. A value the CLI rejects fails the task.
//
// approveForMe 为 true 时加上 --approve-for-me，批准请求走自动审查，并且沙箱是 workspace-write。false 不传。
// When approveForMe is true, --approve-for-me is added. Approval requests go through automatic review, and the sandbox is workspace-write. false omits the flag.
//
// resume 是要接上的会话 id，命令变成 codex exec resume <id>。resumeLast 为 true 时改成 codex exec resume --last，接最近一次会话。两者都设置则失败。都没有则不传 resume，表示新会话。
// resume is the session id to continue, and the command becomes codex exec resume <id>. When resumeLast is true, the command is codex exec resume --last and continues the most recent session. Setting both fails. Setting neither omits resume and starts a new session.
//
// skipGitRepoCheck 为 true 时加上 --skip-git-repo-check，不要求当前目录是 Git 仓库。false 不传，仓库外执行时 CLI 会让这次任务失败。
// When skipGitRepoCheck is true, --skip-git-repo-check is added and the directory does not have to be a Git repository. false omits the flag, and the CLI fails the task when the directory is not a repository.
//
// ephemeral 为 true 时加上 --ephemeral，不把这次会话写进本地记录。false 不传。
// When ephemeral is true, --ephemeral is added and this session is not written to the local record. false omits the flag.
//
// eventName 是 json 为 true 时每一行使用的事件名。去掉空白后为空则用 codex。它不传给 codex。
// eventName is the event name used for each line when json is true. A blank value uses codex. It is not passed to codex.
//
// json 为 false 时用退出码判断任务。退出码是 0 时，result 是 stdout 去掉末尾换行后的文本，sessionId 为空。退出码不是 0 时节点失败，错误文本优先用 stderr，其次 stdout。json 为 true 时，退出码不是 0，或事件里出现 turn.failed 或 error，节点失败。错误文本优先用这些事件里的 message。成功时 result 是最后一条 item.type 为 agent_message 的 item.completed 原文，sessionId 是最后一条 thread.started 的 thread_id。没有这条回答则失败。找不到 codex、启动失败和取消也失败。
// When json is false, the exit code judges the task. When the code is 0, result is stdout without trailing newlines and sessionId is empty. A non-zero code fails the node. The error text uses stderr, then stdout. When json is true, a non-zero exit, or a turn.failed or error event, fails the node. The error text prefers the message in those events. On success, result is the raw last item.completed line whose item.type is agent_message, and sessionId is thread_id from the last thread.started line. A missing answer fails. A missing codex, a failed start, and cancellation also fail.
//
// json 为 true 且节点在 runtime 里执行时，stdout 的每一行去掉行尾换行后，用 eventName 原样发出，数据字段是 line，不解析。runtime 实际事件名是 __CUSTOM__ 加上这个名字。没有 runtime 时不发事件。这些行不作为节点输出。最后那条回答也在事件里。
// When json is true and the node runs inside the runtime, each stdout line is emitted as-is under eventName, without its trailing newline and without parsing. The data field is line. The runtime event name is __CUSTOM__ followed by that name. Without a runtime, no event is emitted. Those lines are not a node output. The final answer line is one of the events.
//
// dir 是启动目录，传给 -C，并且是进程的工作目录。-C 写在 resume 前面，用来盖过被接上的会话原来的目录。去掉空白后为空时，用这次执行时的进程工作目录。非空时先做成绝对路径。结果必须是目录，否则失败。它不在构图时解析。
// dir is the start directory, passed as -C and used as the process working directory. -C is placed before resume so it overrides the directory saved with that session. After trimming, an empty value uses the process working directory at this execution. A non-empty value is made absolute first. The result must be a directory, or the node fails. It is not resolved when the graph is built.
//
// 调用方启动的是这个 codex。取消和 timeout 使用 task context。这个 codex 结束或被取消时，杀掉它所在的进程组。checkpoint 只保留普通 task 输入和这些字段；恢复后重新执行。命令以当前用户权限运行，不是 sandbox。PATH 里需要有 codex。
// The caller starts this codex. Cancel and timeout use the task context. When this codex exits or is canceled, its process group is killed. A checkpoint keeps only the ordinary task input and these fields. Resume runs the node again. The command runs as the current user. This is not a sandbox. codex must be on PATH.
type Codex struct {
	Task             string `json:"task,omitempty"`
	Dir              string `json:"dir,omitempty"`
	JSON             bool   `json:"json,omitempty"`
	Sandbox          string `json:"sandbox,omitempty"`
	ApproveForMe     bool   `json:"approveForMe,omitempty"`
	Resume           string `json:"resume,omitempty"`
	ResumeLast       bool   `json:"resumeLast,omitempty"`
	SkipGitRepoCheck bool   `json:"skipGitRepoCheck,omitempty"`
	Ephemeral        bool   `json:"ephemeral,omitempty"`
	EventName        string `json:"eventName,omitempty"`
}

func (node Codex) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"task":             objects.NewValue(node.Task),
		"dir":              objects.NewValue(node.Dir),
		"json":             objects.NewValue(node.JSON),
		"sandbox":          objects.NewValue(node.Sandbox),
		"approveForMe":     objects.NewValue(node.ApproveForMe),
		"resume":           objects.NewValue(node.Resume),
		"resumeLast":       objects.NewValue(node.ResumeLast),
		"skipGitRepoCheck": objects.NewValue(node.SkipGitRepoCheck),
		"ephemeral":        objects.NewValue(node.Ephemeral),
		"eventName":        objects.NewValue(node.EventName),
	})
	task, err := validation.RequireNonBlankStringInput(input, "task")
	if err != nil {
		return nil, err
	}
	resume, err := validation.RequireInputType[string](input, "resume", "string")
	if err != nil {
		return nil, err
	}
	resume = strings.TrimSpace(resume)
	resumeLast, err := validation.RequireInputType[bool](input, "resumeLast", "boolean")
	if err != nil {
		return nil, err
	}
	if resume != "" && resumeLast {
		return nil, fmt.Errorf("resume and resumeLast are both set")
	}
	dir, err := validation.InputOrZero[string](input, "dir")
	if err != nil {
		return nil, err
	}
	dir, err = local.StartDir(dir)
	if err != nil {
		return nil, err
	}
	jsonMode, err := validation.RequireInputType[bool](input, "json", "boolean")
	if err != nil {
		return nil, err
	}
	sandbox, err := validation.RequireInputType[string](input, "sandbox", "string")
	if err != nil {
		return nil, err
	}
	approveForMe, err := validation.RequireInputType[bool](input, "approveForMe", "boolean")
	if err != nil {
		return nil, err
	}
	skipGitRepoCheck, err := validation.RequireInputType[bool](input, "skipGitRepoCheck", "boolean")
	if err != nil {
		return nil, err
	}
	ephemeral, err := validation.RequireInputType[bool](input, "ephemeral", "boolean")
	if err != nil {
		return nil, err
	}
	eventName, err := validation.RequireInputType[string](input, "eventName", "string")
	if err != nil {
		return nil, err
	}
	eventName = strings.TrimSpace(eventName)
	if eventName == "" {
		eventName = codexEvent
	}
	var emit func(string)
	if jsonMode {
		if sp := graph.GetSpirit(ctx); sp != nil {
			emit = func(line string) {
				sp.EmitEvent(eventName, map[string]*objects.Value{
					"line": objects.NewValue(line),
				})
			}
		}
	}
	stdout, stderr, code, err := local.Command(ctx, codexArgs(task, dir, strings.TrimSpace(sandbox), resume, jsonMode, approveForMe, resumeLast, skipGitRepoCheck, ephemeral), dir, emit)
	if err != nil {
		if err.Error() == `interpreter "codex" not found` {
			return nil, fmt.Errorf("codex not found")
		}
		return nil, err
	}
	result, sessionID, err := codexOutcome(jsonMode, stdout, stderr, code)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{
		"result":    objects.NewValue(result),
		"sessionId": objects.NewValue(sessionID),
	}, nil
}

func codexArgs(task, dir, sandbox, resume string, jsonMode, approveForMe, resumeLast, skipGitRepoCheck, ephemeral bool) []string {
	args := []string{"codex", "exec"}
	if jsonMode {
		args = append(args, "--json")
	}
	if sandbox != "" {
		args = append(args, "--sandbox", sandbox)
	}
	if approveForMe {
		args = append(args, "--approve-for-me")
	}
	if skipGitRepoCheck {
		args = append(args, "--skip-git-repo-check")
	}
	if ephemeral {
		args = append(args, "--ephemeral")
	}
	args = append(args, "-C", dir)
	if resumeLast {
		args = append(args, "resume", "--last", task)
	} else if resume != "" {
		args = append(args, "resume", resume, task)
	} else {
		args = append(args, task)
	}
	return args
}

type codexEventLine struct {
	Type     string `json:"type"`
	ThreadID string `json:"thread_id"`
	Message  string `json:"message"`
	Item     struct {
		Type string `json:"type"`
	} `json:"item"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func codexOutcome(jsonMode bool, stdout, stderr string, code int) (string, string, error) {
	text := strings.TrimRight(stdout, "\r\n")
	if !jsonMode {
		if code != 0 {
			return "", "", fmt.Errorf("codex task failed: %s", codexFailText(text, stderr, code))
		}
		return text, "", nil
	}
	var lastAnswer, threadID, failed string
	for _, line := range strings.Split(stdout, "\n") {
		raw := strings.TrimSpace(line)
		if raw == "" {
			continue
		}
		var event codexEventLine
		if json.Unmarshal([]byte(raw), &event) != nil {
			continue
		}
		switch event.Type {
		case "thread.started":
			if event.ThreadID != "" {
				threadID = event.ThreadID
			}
		case "item.completed":
			if event.Item.Type == "agent_message" {
				lastAnswer = raw
			}
		case "turn.failed":
			if event.Error.Message != "" {
				failed = event.Error.Message
			} else {
				failed = raw
			}
		case "error":
			if event.Message != "" {
				failed = event.Message
			} else if event.Error.Message != "" {
				failed = event.Error.Message
			} else {
				failed = raw
			}
		}
	}
	if code != 0 || failed != "" {
		message := failed
		if message == "" {
			message = codexFailText(text, stderr, code)
		}
		return "", "", fmt.Errorf("codex task failed: %s", message)
	}
	if lastAnswer == "" {
		return "", "", fmt.Errorf("codex result is missing")
	}
	return lastAnswer, threadID, nil
}

func codexFailText(stdout, stderr string, code int) string {
	if text := strings.TrimSpace(stderr); text != "" {
		return text
	}
	if text := strings.TrimSpace(stdout); text != "" {
		return text
	}
	return fmt.Sprintf("exit %d", code)
}
