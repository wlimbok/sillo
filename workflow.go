package sillo

import (
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/ai"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

const (
	agentLoopDock = "loop"
	agentWaitMail = "wait"
)

type AgentConfig struct {
	// GraphId 在使用 Storer + ThreadId 跨 Launch 续接会话时必须保持稳定；同一 ThreadId 的 Launch 由调用方串行化。
	GraphId string
	// LLM 在每次模型调用时执行，返回这次使用的模型。nil 表示没有模型。它和返回的模型会被多个 Agent frame 并发调用，实现必须并发安全。
	// LLM runs on each model call and returns the model for that call. Nil means there is no model. It and the model it returns may be called concurrently across agent frames, so both must be concurrency-safe.
	LLM spec.LLMGetter
	// FunctionTools 在每次模型调用时取出函数工具定义，放在图上的工具前面，同名时图上的定义留下。按名字查找时也会调用。nil 表示没有函数工具。functionTools 和 tools 始终在图上。functionTools 的 Tools 在这时返回 nil，定义是空列表。tools 的 Tools 也返回 nil。loopTool 把这次调用原样送进 loopToolCall。loopToolCall 不自带 Tool，用 tools 给出的 toolKey 取 spec.ToolGetter。返回 nil 表示这批工具不存在，按名字查找得到 nil。它和返回的 Tool 会被多个 Agent frame 并发调用，实现必须并发安全。
	// FunctionTools is read on each model call. Those function-tool definitions are placed before the graph tools, and the same name keeps the graph definition. Lookup by name calls it too. Nil means there are no function tools. functionTools and tools stay on the graph. functionTools' Tools returns nil then, so the definitions are an empty list. tools' Tools also returns nil. loopTool forwards this call unchanged to loopToolCall. loopToolCall does not carry its own Tool. It takes the toolKey from tools and resolves a spec.ToolGetter. A nil map means this tool table is absent, and lookup by name returns nil. It and the tools it returns may run concurrently across agent frames, so both must be concurrency-safe.
	FunctionTools spec.ToolsGetter
	// TavilyApiKey 是 TavilySearch 的密钥。空值仍会发出请求，接口通常会拒绝。
	// TavilyApiKey is the key for TavilySearch. An empty value is still sent, and the endpoint usually rejects it.
	TavilyApiKey string
	// SkillRoots 是存放 skill 的根目录。每个目录下的每个子目录是一份 skill。ReadFile、WriteFile、EditFile 允许这些目录，也允许这次运行解析出的工作目录。不写进工具说明，也不进入 prompt。
	// SkillRoots lists root directories that contain skills. Each subdirectory of each root is one skill. ReadFile, WriteFile, and EditFile allow these directories and the working directory resolved for this run. This is not written into the tool description or the prompt.
	SkillRoots []string
	// AsyncTools 是异步执行的工具名。spawnAgent 总是异步，不用写在这里。空列表表示其余工具调用都同步完成。模型看不到这份名单。
	// AsyncTools lists tool names that run asynchronously. spawnAgent is always asynchronous and is not listed here. An empty list keeps every other tool call in this graph synchronous. The model does not see this list.
	AsyncTools []string
}

// NewAgent 返回一张 agent 图。输入是 messages。SkillRoots 是存放 skill 的根目录，每个目录下的每个子目录是一份 skill，和实际工作目录一起写在 ReadFile、WriteFile、EditFile 的 roots 上。这次运行的输入 pwd 在进入循环前用 PathAbs 解析成绝对路径。没传或是空字符串时，空路径的结果是解析当时的进程工作目录。只含空白的字符串不是空路径。解析结果写入 shared，prompt、localBash 和文件工具都读这一次的值。主 agent 进入循环前先读 shared 里的 messages，没有就是空数组，再把这次输入的 messages 接在后面。循环仍从本 frame 的 cargo 读写 messages。frame 名是 mainAgent 时，没有工具调用的模型回复写进 shared，合并后的工具消息也写进 shared。子 agent 不写这份。文件工具的 roots 是 SkillRoots 再接上这个目录。这些节点的 roots 或 dir 输入没连上时用节点上的值，连上的值优先，空列表也算。prompt、tools 和 allowedTools 只进 LLMCaller。prompt 不进入循环路由。循环 Promise 完成时，结果是这一轮的 message。失败时结果是 error，图不因此失败。循环发生在当前 frame 内。spawnAgent 总是异步。AsyncTools 里的工具也先回执，并登记这些 task。complete 先取得当前 frame 的 asyncTasks 锁，再读取这个 task 的 Promise，并组成 parts。成功时先放一段文本，内容是 task succeeded 和 task 名，再接上结果里的 parts。失败时只放一段文本，内容是 task failed、task 名和 error。然后用这些 parts 组成一条 user message，读取当前 frame id，以 message 类型把 body.message 投回当前 frame，再从名单里去掉这个 task，然后放开这把锁。这条链不接回循环。无工具分支先拿这把锁读名单，读完就放。名单里还有任务时，这一轮会等 message 信。登记拿的是同一把锁。每一轮进入模型前重写还在运行的亲属：自己、dock 同为 loop 的父级、兄弟和子级。task 写在该 frame 的 des 上，没有就是空字符串。spawnAgent 的 name 和 task 必填。sendAgent 投一条 user message。第一条 text part 在 reply 为 false 时是 From {发送方}.，为 true 时是 From {发送方}. You must reply with sendAgent to {发送方}.。第二条是 text。body.from 仍是发送方 loop 的名字，用来划掉等待名单，不在第二条里。reply 为 true 时把对方名字用 wait 投回 loop。工具结果和没有工具调用从同一个 TakeMails 收 message。非工具入口带上是否还要等异步任务、要接上的旧消息，以及 final 为 true。工具入口不等信，final 为 false，旧消息是刚追加的工具消息。先把当前 wait 信里的名字并进 replyWait，再按 from 去掉已回复的，并去掉已经不在跑的。final 为 true 且没有新信时，名单空了就结束这轮；还有人就写回名单，至少等一秒再从非工具入口读一次。其余情况写回名单并把新信接上后继续循环。
// NewAgent returns an agent graph. The input is messages. SkillRoots lists root directories that contain skills. Each subdirectory of each root is one skill. Together with the actual working directory they are written on the roots input of ReadFile, WriteFile, and EditFile. The pwd input of this run is resolved with PathAbs before the loop starts. When pwd is omitted or empty, the empty path is the process working directory at that moment. A string of only whitespace is not an empty path. The resolved path is written to shared, and the prompt, localBash, and the file tools all read that one value. Before the main agent enters the loop, messages are read from shared. An absent value is an empty array, and this launch's messages are appended. The loop still reads and writes messages in the current frame's cargo. When the frame name is mainAgent, a model reply with no tool call is written to shared, and merged tool messages are written to shared as well. A child agent does not write that shared value. File-tool roots are SkillRoots followed by that directory. Those roots or dir inputs use the value on the node when unconnected. A connected value wins, including an empty list. prompt, tools, and allowedTools go only to LLMCaller. The prompt does not enter the loop router. When the loop Promise completes, the result is this turn's message. When it fails, the result is error, and the graph does not fail for that. The loop runs in the current frame. spawnAgent is always asynchronous. Tools listed in AsyncTools also emit a receipt first and register those tasks. complete takes the current frame's asyncTasks lock first, then reads that task's Promise and assembles parts. On success the first part is text, task succeeded and the task name, followed by the result parts. On failure the only part is text, task failed, the task name, and the error. Those parts then become one user message. The current frame id is read, and the message is posted back to the current frame as type message in body.message. This task is then removed from the list, and the lock is released. That chain does not rejoin the loop. The no-tool branch takes this lock before reading the list and releases it before waiting. While a task is still listed, this turn waits for a message mail. Registering takes the same lock. Before every model call the prompt is rebuilt with the running family: self, a parent whose dock is also loop, siblings, and children. task is stored on that frame's des, and a missing task is an empty string. spawnAgent requires name and task. sendAgent posts one user message. The first text part is From {sender}. when reply is false, and From {sender}. You must reply with sendAgent to {sender}. when reply is true. The second text part is text. body.from remains the sender loop's name, used to clear the wait list, and is not in the second part. reply true posts the target name back to the loop as wait. Tool results and a turn with no tool call take message mail through the same TakeMails. The no-tool entrance supplies whether an async task is still pending, the messages to append to, and final true. The tool entrance does not wait, final is false, and the messages to append are the ones just extended with the tool message. names from the current wait mail are merged into replyWait first, and from then removes agents that have replied, and agents whose loop is no longer running are removed too. When final is true and there is no new mail, an empty list ends the turn. A list that still has names is written back, and the no-tool entrance is read again after at least one second. Otherwise the list is written back, the new mail is appended, and the loop continues.
func NewAgent(cfg AgentConfig) (*graph.Graph, error) {
	if cfg.LLM == nil {
		return nil, fmt.Errorf("agent requires LLM")
	}
	const (
		loopTrigger             = "loopTrigger"
		readLoopPromise         = "readLoopPromise"
		loopPromiseSwitch       = "loopPromiseSwitch"
		expandLoopResult        = "expandLoopResult"
		messageFromLoopFields   = "messageFromLoopFields"
		loopPromiseError        = "loopPromiseError"
		loopPromiseOutput       = "loopPromiseOutput"
		loopDock                = agentLoopDock
		loopSetFrameName        = "loopSetFrameName"
		loopSetFrameDes         = "loopSetFrameDes"
		loopStoreMessages       = "loopStoreMessages"
		loopReadMessages        = "loopReadMessages"
		loopLLM                 = "loopLLM"
		loopTurnFields          = "loopTurnFields"
		loopFinalFields         = "loopFinalFields"
		loopMailFromToolMeet    = "loopMailFromToolMeet"
		loopMailFromFinalMeet   = "loopMailFromFinalMeet"
		loopMailToolMark        = "loopMailToolMark"
		loopMailFinalMark       = "loopMailFinalMark"
		loopMailEnter           = "loopMailEnter"
		loopMailNone            = "loopMailNone"
		loopMailAnd             = "loopMailAnd"
		loopMailRouter          = "loopMailRouter"
		loopMailSave            = "loopMailSave"
		loopMailRemain          = "loopMailRemain"
		loopMailRemainRouter    = "loopMailRemainRouter"
		loopLLMAppend           = "loopLLMAppend"
		savedMessages           = "savedMessages"
		emptyMessages           = "emptyMessages"
		savedOrEmpty            = "savedOrEmpty"
		messageMerge            = "messageMerge"
		loopFrameInfo           = "loopFrameInfo"
		loopFrameName           = "loopFrameName"
		loopMainName            = "loopMainName"
		loopIsMain              = "loopIsMain"
		shareUpdated            = "shareUpdated"
		setSharedUpdated        = "setSharedUpdated"
		shareStored             = "shareStored"
		setSharedStored         = "setSharedStored"
		loopLLMPass             = "loopLLMPass"
		loopToolValve           = "loopToolValve"
		loopToolRouter          = "loopToolRouter"
		loopTool                = "loopTool"
		loopToolCall            = "loopToolCall"
		loopToolMessage         = "loopToolMessage"
		loopToolAppend          = "loopToolAppend"
		loopTakeMessages        = "loopTakeMessages"
		loopMailObjects         = "loopMailObjects"
		loopMailMessages        = "loopMailMessages"
		loopMergeMessages       = "loopMergeMessages"
		loopMailMessageMapper   = "loopMailMessageMapper"
		loopGraphResults        = "loopGraphResults"
		agentInput              = "agentInput"
		mainAgentName           = "mainAgentName"
		pwdAbs                  = "pwdAbs"
		agentRoots              = "agentRoots"
		setPwd                  = "setPwd"
		setRoots                = "setRoots"
		pwdRead                 = "pwdRead"
		readFileRun             = "readFileRun"
		writeFileRun            = "writeFileRun"
		editFileRun             = "editFileRun"
		localBashRun            = "localBashRun"
		readFileRoots           = "readFileRoots"
		writeFileRoots          = "writeFileRoots"
		editFileRoots           = "editFileRoots"
		localBashDir            = "localBashDir"
		spawnAgentName          = "spawnAgent"
		askUserQuestions        = "askUserQuestions"
		readFile                = "readFile"
		writeFile               = "writeFile"
		editFile                = "editFile"
		localBash               = "localBash"
		webFetch                = "webFetch"
		tavilySearch            = "tavilySearch"
		skill                   = "skill"
		loopAsyncClear          = "loopAsyncClear"
		loopAsyncReceipt        = "loopAsyncReceipt"
		loopAsyncRead           = "loopAsyncRead"
		loopAsyncConcat         = "loopAsyncConcat"
		loopAsyncWrite          = "loopAsyncWrite"
		loopAsyncLock           = "loopAsyncLock"
		loopAsyncUnlock         = "loopAsyncUnlock"
		loopAsyncCompleteLock   = "loopAsyncCompleteLock"
		loopAsyncCompleteUnlock = "loopAsyncCompleteUnlock"
		loopAsyncNames          = "loopAsyncNames"
		loopAsyncStatus         = "loopAsyncStatus"
		loopAsyncBranch         = "loopAsyncBranch"
		loopAsyncOkLead         = "loopAsyncOkLead"
		loopAsyncFailLead       = "loopAsyncFailLead"
		loopAsyncFailSep        = "loopAsyncFailSep"
		loopAsyncOkText         = "loopAsyncOkText"
		loopAsyncFailText       = "loopAsyncFailText"
		loopAsyncOkPart         = "loopAsyncOkPart"
		loopAsyncFailPart       = "loopAsyncFailPart"
		loopAsyncOkWrap         = "loopAsyncOkWrap"
		loopAsyncFailWrap       = "loopAsyncFailWrap"
		loopAsyncOkBody         = "loopAsyncOkBody"
		loopAsyncOkJoin         = "loopAsyncOkJoin"
		loopAsyncOkGate         = "loopAsyncOkGate"
		loopAsyncFailGate       = "loopAsyncFailGate"
		loopAsyncParts          = "loopAsyncParts"
		loopAsyncMessage        = "loopAsyncMessage"
		loopAsyncMailBody       = "loopAsyncMailBody"
		loopAsyncMailType       = "loopAsyncMailType"
		loopAsyncMailObject     = "loopAsyncMailObject"
		loopAsyncMailList       = "loopAsyncMailList"
		loopAsyncMails          = "loopAsyncMails"
		loopAsyncFrame          = "loopAsyncFrame"
		loopAsyncFrameId        = "loopAsyncFrameId"
		loopAsyncPost           = "loopAsyncPost"
		loopAsyncRemoveRead     = "loopAsyncRemoveRead"
		loopAsyncRemoveWhere    = "loopAsyncRemoveWhere"
		loopAsyncRemoveFind     = "loopAsyncRemoveFind"
		loopAsyncRemove         = "loopAsyncRemove"
		loopAsyncRemoveWrite    = "loopAsyncRemoveWrite"
		loopAsyncCargo          = "loopAsyncCargo"
		loopAsyncWaitLock       = "loopAsyncWaitLock"
		loopAsyncWaitUnlock     = "loopAsyncWaitUnlock"
		loopAsyncPromises       = "loopAsyncPromises"
		loopAsyncPending        = "loopAsyncPending"
		loopPromptMix           = "loopPromptMix"
		sendAgentName           = "sendAgent"
		sendAgentRun            = "sendAgentRun"
		loopClearTask           = "loopClearTask"
		loopTaskInfo            = "loopTaskInfo"
		loopListFrames          = "loopListFrames"
	)
	const loopPromise = "agentLoop"
	mailMessageMapper, err := (&graph.Builder{}).
		AddActor("mailBody", base.ObjectGetField{Key: "body"}, &graph.NodeOptions{
			Next: []string{"mailMessage"},
			Keymaps: map[string]map[string]string{
				"mailMessage": {"result": "object"},
			},
		}).
		AddActor("mailMessage", base.ObjectGetField{Key: "message"}, nil).
		SetEntry("mailBody", map[string]string{"item": "object"}).
		SetExit("mailMessage", nil).
		Build()
	if err != nil {
		return nil, err
	}
	notBlankName, err := (&graph.Builder{}).
		AddActor("name", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Next:    []string{"blank"},
			Keymaps: map[string]map[string]string{"blank": {"result": "left"}},
		}).
		AddActor("empty", base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"blank": {"value": "right"}},
		}).
		AddActor("blank", base.Equal{}, &graph.NodeOptions{
			Next:    []string{"keep"},
			Keymaps: map[string]map[string]string{"keep": {"result": "left"}},
		}).
		AddActor("keep", base.Not{}, nil).
		SetEntry("name", map[string]string{"item": "object"}).
		SetExit("keep", nil).
		Build()
	if err != nil {
		return nil, err
	}
	nameOf, err := (&graph.Builder{}).
		AddActor("name", base.ObjectGetField{Key: "name"}, nil).
		SetEntry("name", map[string]string{"item": "object"}).
		SetExit("name", nil).
		Build()
	if err != nil {
		return nil, err
	}
	fromName, err := (&graph.Builder{}).
		AddActor("body", base.ObjectGetField{Key: "body"}, &graph.NodeOptions{
			Next: []string{"has"},
			Keymaps: map[string]map[string]string{
				"has": {"result": "object"},
				"got": {"result": "object"},
			},
		}).
		AddActor("has", base.ObjectHasField{Key: "from"}, &graph.NodeOptions{
			Next:    []string{"pick"},
			Keymaps: map[string]map[string]string{"pick": {"result": "value"}},
		}).
		AddRouter("pick", base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: "got", Payload: map[string]*objects.Value{}}},
			"false": {{Target: "blank", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{"got", "blank"}}).
		AddActor("got", base.ObjectGetField{Key: "from"}, &graph.NodeOptions{Next: []string{"gotMeet"}}).
		AddActor("word", base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"blank": {"value": "a"}},
		}).
		AddActor("blank", base.StringConcat{}, &graph.NodeOptions{Next: []string{"blankMeet"}}).
		AddActor("out", base.Pass{}, nil).
		SetEntry("body", map[string]string{"item": "object"}).
		SetExit("out", nil).
		AddRouter("gotMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "out"}},
		}}, &graph.NodeOptions{Next: []string{"out"}}).
		AddRouter("blankMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "out"}},
		}}, &graph.NodeOptions{Next: []string{"out"}}).
		Build()
	if err != nil {
		return nil, err
	}
	replyName, err := (&graph.Builder{}).
		AddActor("body", base.ObjectGetField{Key: "body"}, &graph.NodeOptions{
			Next: []string{"has"},
			Keymaps: map[string]map[string]string{
				"has": {"result": "object"},
				"got": {"result": "object"},
			},
		}).
		AddActor("has", base.ObjectHasField{Key: "name"}, &graph.NodeOptions{
			Next:    []string{"pick"},
			Keymaps: map[string]map[string]string{"pick": {"result": "value"}},
		}).
		AddRouter("pick", base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: "got", Payload: map[string]*objects.Value{}}},
			"false": {{Target: "blank", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{"got", "blank"}}).
		AddActor("got", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{Next: []string{"gotMeet"}}).
		AddActor("word", base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"blank": {"value": "a"}},
		}).
		AddActor("blank", base.StringConcat{}, &graph.NodeOptions{Next: []string{"blankMeet"}}).
		AddActor("out", base.Pass{}, nil).
		SetEntry("body", map[string]string{"item": "object"}).
		SetExit("out", nil).
		AddRouter("gotMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "out"}},
		}}, &graph.NodeOptions{Next: []string{"out"}}).
		AddRouter("blankMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "out"}},
		}}, &graph.NodeOptions{Next: []string{"out"}}).
		Build()
	if err != nil {
		return nil, err
	}
	notBlankString, err := (&graph.Builder{}).
		AddActor("empty", base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"blank": {"value": "right"}},
		}).
		AddActor("blank", base.Equal{}, &graph.NodeOptions{
			Next:    []string{"keep"},
			Keymaps: map[string]map[string]string{"keep": {"result": "left"}},
		}).
		AddActor("keep", base.Not{}, nil).
		SetEntry("blank", map[string]string{"item": "left"}).
		SetExit("keep", nil).
		Build()
	if err != nil {
		return nil, err
	}
	familyLine, err := (&graph.Builder{}).
		AddActor("in", base.Pass{}, &graph.NodeOptions{
			Next: []string{"name", "des"},
			Keymaps: map[string]map[string]string{
				"name": {"item": "object"},
				"des":  {"item": "object"},
			},
		}).
		AddActor("dash", base.Const{Value: "- "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"line": {"value": "a"}},
		}).
		AddActor("colon", base.Const{Value: ": "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"line": {"value": "c"}},
		}).
		AddActor("name", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Next:    []string{"line"},
			Keymaps: map[string]map[string]string{"line": {"result": "b"}},
		}).
		AddActor("des", base.ObjectGetField{Key: "des"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"line": {"result": "d"}},
		}).
		AddActor("line", base.StringConcat{}, nil).
		SetEntry("in", nil).
		SetExit("line", nil).
		Build()
	if err != nil {
		return nil, err
	}
	empty := map[string]*objects.Value{}
	asyncTools := append([]string{}, cfg.AsyncTools...)
	seenSpawn := false
	for _, name := range asyncTools {
		if name == spawnAgentName {
			seenSpawn = true
			break
		}
	}
	if !seenSpawn {
		asyncTools = append(asyncTools, spawnAgentName)
	}
	b := (&graph.Builder{}).
		AddActor(readLoopPromise, runtime.GetPromise{Name: loopPromise}, &graph.NodeOptions{
			Next: []string{loopPromiseSwitch},
			Keymaps: map[string]map[string]string{
				loopPromiseSwitch: {"id": "", "status": "value", "result": "result", "error": "error"},
			},
		}).
		AddRouter(loopPromiseSwitch, base.SwitchRouter[string]{Branches: map[string][]graph.Route{
			graph.PromiseCompleted: {{Target: expandLoopResult}},
			"_":                    {{Target: loopPromiseError}},
		}}, &graph.NodeOptions{
			Next: []string{expandLoopResult, loopPromiseError},
			Keymaps: map[string]map[string]string{
				expandLoopResult: {"result": "object"},
			},
		}).
		AddActor(expandLoopResult, base.ObjectExpand{}, &graph.NodeOptions{
			Next: []string{messageFromLoopFields},
		}).
		AddActor(messageFromLoopFields, ai.MessageFromFields{}, &graph.NodeOptions{
			Next: []string{loopPromiseOutput},
			Keymaps: map[string]map[string]string{
				loopPromiseOutput: {"message": "message"},
			},
		}).
		AddActor(loopPromiseError, base.InputPick{Keys: []string{"error"}}, &graph.NodeOptions{
			Next: []string{loopPromiseOutput},
		}).
		AddActor(loopPromiseOutput, base.Pass{}, nil).
		AddActor(loopDock, base.Pass{}, &graph.NodeOptions{
			Dock: true,
			Next: []string{loopSetFrameName},
			Keymaps: map[string]map[string]string{
				loopSetFrameName:  {"agentName": "name", "name": "name"},
				loopSetFrameDes:   {"task": "des"},
				loopStoreMessages: {"messages": "value"},
				loopLLM:           {"allowedTools": "allowedTools", "messages": ""},
			},
		}).
		// loopFrameInfo、loopMainName 和 loopIsMain 不进 Next。shareUpdated 和 shareStored 要判断结果时由 keymap 拉起，这两次都在 SetFrameName 之后。
		// loopFrameInfo, loopMainName, and loopIsMain are not in Next. Keymap pulls them when shareUpdated or shareStored needs the check. Both writes happen after SetFrameName.
		AddActor(loopSetFrameName, runtime.SetFrameName{}, &graph.NodeOptions{
			Next: []string{loopSetFrameDes},
		}).
		AddActor(loopSetFrameDes, runtime.SetFrameDes{}, &graph.NodeOptions{
			Next: []string{loopAsyncClear},
		}).
		AddActor(loopFrameInfo, runtime.GetRuntimeInfo{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopFrameName: {"frameInfo": "object"},
			},
		}).
		AddActor(loopFrameName, base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopIsMain: {"result": "left"},
			},
		}).
		AddActor(loopMainName, base.Const{Value: "mainAgent"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopIsMain: {"value": "right"},
			},
		}).
		AddActor(loopIsMain, base.Equal{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				shareUpdated: {"result": "value"},
				shareStored:  {"result": "value"},
			},
		}).
		AddActor(loopAsyncClear, runtime.SetCargo{Key: "asyncTasks", Value: []any{}}, &graph.NodeOptions{Next: []string{loopStoreMessages, loopTaskInfo}}).
		AddActor(loopStoreMessages, runtime.SetCargo{Key: "messages"}, &graph.NodeOptions{
			Next: []string{loopReadMessages},
		}).
		AddActor(loopReadMessages, runtime.GetCargo{Key: "messages"}, &graph.NodeOptions{
			Next: []string{loopListFrames},
			Keymaps: map[string]map[string]string{
				loopLLM:       {"value": "messages"},
				loopLLMAppend: {"value": "array", "exists": ""},
			},
		}).
		AddActor(loopLLM, ai.LLMCaller{LLM: cfg.LLM}, &graph.NodeOptions{
			Next: []string{loopLLMAppend},
			Keymaps: map[string]map[string]string{
				loopLLMAppend:   {"message": "message"},
				loopFinalFields: {"message": "message"},
				loopLLMPass:     {"message": "message"},
			},
		}).
		AddActor(loopTurnFields, ai.FieldsFromMessage{}, &graph.NodeOptions{
			Next: []string{loopToolValve},
			Keymaps: map[string]map[string]string{
				loopToolValve: {"id": "", "role": ""},
			},
		}).
		AddActor(loopFinalFields, ai.FieldsFromMessage{}, nil).
		AddActor(loopLLMAppend, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{loopLLMPass},
			Keymaps: map[string]map[string]string{
				loopToolAppend:        {"result": "array"},
				loopMailFromFinalMeet: {"result": "existing"},
				setSharedUpdated:      {"result": "value"},
			},
		}).
		AddRouter(loopLLMPass, ai.MessagePartsRouter{Branches: map[string][]graph.Route{
			spec.ToolCallMessage: {{Target: loopTurnFields}},
			"_":                  {{Target: shareUpdated}},
		}}, &graph.NodeOptions{
			Next: []string{loopTurnFields, shareUpdated},
		}).
		AddRouter(shareUpdated, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: setSharedUpdated, Payload: map[string]*objects.Value{}}, {Target: loopAsyncWaitLock, Payload: map[string]*objects.Value{}}},
			"false": {{Target: loopAsyncWaitLock, Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{
			Next: []string{setSharedUpdated, loopAsyncWaitLock},
		}).
		AddActor(setSharedUpdated, runtime.SetShared{Key: "messages"}, nil).
		AddActor(loopAsyncWaitLock, graph.AcquireMutex{Key: "asyncTasks", FrameLocal: true}, &graph.NodeOptions{
			Next: []string{loopAsyncCargo},
		}).
		AddActor(loopAsyncCargo, runtime.GetCargo{Key: "asyncTasks"}, &graph.NodeOptions{
			Next: []string{loopAsyncPromises},
			Keymaps: map[string]map[string]string{
				loopAsyncPromises: {"value": "value", "exists": ""},
			},
		}).
		AddActor(loopAsyncPromises, base.ArrayEmpty{}, &graph.NodeOptions{
			Next: []string{loopAsyncPending},
			Keymaps: map[string]map[string]string{
				loopAsyncPending: {"result": "left"},
			},
		}).
		AddActor(loopAsyncPending, base.Not{}, &graph.NodeOptions{
			Next: []string{loopAsyncWaitUnlock},
		}).
		AddActor(loopAsyncWaitUnlock, graph.ReleaseMutex{Key: "asyncTasks", FrameLocal: true}, &graph.NodeOptions{
			Next: []string{loopMailFromFinalMeet},
			Keymaps: map[string]map[string]string{
				loopMailFromFinalMeet: {"result": "wait"},
			},
		}).
		AddActor(loopMailFinalMark, base.Const{Value: true}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{loopMailFromFinalMeet: {"value": "final"}},
		}).
		AddActor(loopMailToolMark, base.Const{Value: false}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{loopMailFromToolMeet: {"value": "final"}},
		}).
		AddActor(loopMailEnter, base.Pass{}, &graph.NodeOptions{
			Next: []string{loopTakeMessages},
			Keymaps: map[string]map[string]string{
				loopTakeMessages:  {"wait": "wait"},
				loopMergeMessages: {"existing": "existing"},
				loopMailAnd:       {"final": "left"},
			},
		}).
		AddActor(loopMailNone, base.ArrayEmpty{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{loopMailAnd: {"result": "right"}},
		}).
		AddActor(loopMailAnd, base.And{}, &graph.NodeOptions{
			Next:    []string{loopMailRouter},
			Keymaps: map[string]map[string]string{loopMailRouter: {"result": "value"}},
		}).
		AddRouter(loopMailRouter, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: loopMailRemain, Payload: map[string]*objects.Value{}}},
			"false": {{Target: loopMergeMessages, Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{loopMailRemain, loopMergeMessages}}).
		AddActor(loopMailSave, runtime.SetCargo{Key: "replyWait"}, &graph.NodeOptions{Next: []string{loopMailAnd}}).
		AddActor(loopMailRemain, base.ArrayEmpty{}, &graph.NodeOptions{
			Next:    []string{loopMailRemainRouter},
			Keymaps: map[string]map[string]string{loopMailRemainRouter: {"result": "value"}},
		}).
		AddRouter(loopMailRemainRouter, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: loopFinalFields, Payload: map[string]*objects.Value{}}},
			"false": {{Target: "loopReplySleep", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{loopFinalFields, "loopReplySleep"}}).
		AddRouter(loopToolValve, ai.ToolValve{Branches: map[string][]graph.Route{
			"call":    {{Target: loopToolRouter}},
			"result":  {{Target: loopToolMessage}},
			"collect": {{Target: loopGraphResults}},
		}}, &graph.NodeOptions{
			Next: []string{loopToolRouter, loopToolMessage, loopGraphResults},
		}).
		AddActor(loopToolMessage, ai.MessageFromFields{Role: spec.RoleTool}, &graph.NodeOptions{
			Next: []string{loopToolAppend},
			Keymaps: map[string]map[string]string{
				loopToolAppend: {"message": "message"},
			},
		}).
		AddRouter(loopToolRouter, ai.ToolRouter{
			Async: asyncTools,
			Branches: map[string][]graph.Route{
				readFile:         {{Target: readFile}},
				writeFile:        {{Target: writeFile}},
				editFile:         {{Target: editFile}},
				localBash:        {{Target: localBash}},
				webFetch:         {{Target: webFetch}},
				tavilySearch:     {{Target: tavilySearch}},
				skill:            {{Target: skill}},
				spawnAgentName:   {{Target: loopDock}},
				sendAgentName:    {{Target: sendAgentName}},
				askUserQuestions: {{Target: askUserQuestions}},
				"_":              {{Target: loopTool}},
				"receipt":        {{Target: loopAsyncReceipt}},
				"register":       {{Target: loopAsyncLock}},
				"complete":       {{Target: loopAsyncCompleteLock}},
			},
		}, &graph.NodeOptions{Next: []string{readFile, writeFile, editFile, localBash, webFetch, tavilySearch, skill, loopDock, sendAgentName, askUserQuestions, loopTool, loopAsyncReceipt, loopAsyncLock, loopAsyncCompleteLock}}).
		AddActor(readFile, base.Pass{}, &graph.NodeOptions{Dock: true, Next: []string{readFileRun}}).
		AddActor(readFileRoots, runtime.GetOneShared{Key: "agentRoots"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{readFileRun: {"value": "roots", "exists": ""}}}).
		AddActor(readFileRun, ai.ReadFile{}, nil).
		AddActor(writeFile, base.Pass{}, &graph.NodeOptions{Dock: true, Next: []string{writeFileRun}}).
		AddActor(writeFileRoots, runtime.GetOneShared{Key: "agentRoots"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{writeFileRun: {"value": "roots", "exists": ""}}}).
		AddActor(writeFileRun, ai.WriteFile{}, nil).
		AddActor(editFile, base.Pass{}, &graph.NodeOptions{Dock: true, Next: []string{editFileRun}}).
		AddActor(editFileRoots, runtime.GetOneShared{Key: "agentRoots"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{editFileRun: {"value": "roots", "exists": ""}}}).
		AddActor(editFileRun, ai.EditFile{}, nil).
		AddActor(localBash, base.Pass{}, &graph.NodeOptions{Dock: true, Next: []string{localBashRun}}).
		AddActor(localBashDir, runtime.GetOneShared{Key: "agentPwd"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{localBashRun: {"value": "dir", "exists": ""}}}).
		AddActor(localBashRun, ai.LocalBash{}, nil).
		AddActor(webFetch, ai.WebFetch{}, &graph.NodeOptions{Dock: true}).
		AddActor(tavilySearch, ai.TavilySearch{ApiKey: cfg.TavilyApiKey}, &graph.NodeOptions{Dock: true}).
		AddActor(skill, ai.Skill{Roots: cfg.SkillRoots}, &graph.NodeOptions{Dock: true}).
		AddActor(askUserQuestions, ai.AskUserQuestions{}, &graph.NodeOptions{Dock: true}).
		AddActor(loopTool, base.Pass{}, &graph.NodeOptions{
			Dock: true,
			Next: []string{loopToolCall},
		}).
		AddActor(loopToolCall, ai.ToolCaller{}, nil).
		AddActor(loopToolAppend, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{loopMailFromToolMeet},
			Keymaps: map[string]map[string]string{
				loopMailFromToolMeet: {"result": "existing"},
			},
		}).
		AddActor(loopTakeMessages, runtime.TakeMails{Types: []string{"message"}}, &graph.NodeOptions{
			Next: []string{loopMailObjects},
			Keymaps: map[string]map[string]string{
				loopMailObjects: {"mails": "mails"},
			},
		}).
		AddActor(loopMailObjects, runtime.ObjectsFromMails{}, &graph.NodeOptions{
			Next: []string{loopMailMessages},
			Keymaps: map[string]map[string]string{
				loopMailMessages: {"objects": "array"},
				"loopMailMap":    {"objects": "array"},
			},
		}).
		AddGraphActor(loopMailMessageMapper, func() (*graph.Graph, error) { return mailMessageMapper, nil }, nil).
		AddActor(loopMailMessages, base.ArrayMap{Mapper: loopMailMessageMapper}, &graph.NodeOptions{
			Next: []string{loopMailNone, "loopMailCargo"},
			Keymaps: map[string]map[string]string{
				loopMergeMessages: {"result": "newMessages"},
				loopMailNone:      {"result": "value"},
			},
		}).
		AddActor(loopMergeMessages, base.ArrayConcat{}, &graph.NodeOptions{
			Next: []string{shareStored},
			Keymaps: map[string]map[string]string{
				shareStored:     {"result": "messages"},
				setSharedStored: {"result": "value"},
			},
		}).
		AddRouter(loopTrigger, base.PassRouter{Branches: map[string][]graph.Route{
			"_": {
				{Target: loopDock, As: loopPromise},
				{Target: readLoopPromise, Await: []string{loopPromise}},
			},
		}}, &graph.NodeOptions{
			Next: []string{loopDock, readLoopPromise},
		}).
		AddRouter(shareStored, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: setSharedStored, Payload: map[string]*objects.Value{}}, {Target: loopStoreMessages}},
			"false": {{Target: loopStoreMessages}},
		}}, &graph.NodeOptions{
			Next: []string{setSharedStored, loopStoreMessages},
			Keymaps: map[string]map[string]string{
				loopStoreMessages: {"messages": "value", "value": ""},
			},
		}).
		AddActor(setSharedStored, runtime.SetShared{Key: "messages"}, nil).
		AddActor(loopGraphResults, ai.ToolResultsCollector{}, &graph.NodeOptions{
			Next: []string{loopToolValve},
			Keymaps: map[string]map[string]string{
				loopToolValve: {"parts": "parts"},
			},
		}).
		AddAsync(loopTrigger, []string{loopDock}).
		AddAsync(loopToolRouter, []string{readFile, writeFile, editFile, localBash, webFetch, tavilySearch, skill, loopDock, sendAgentName, askUserQuestions, loopTool}).
		AddActor(loopAsyncReceipt, base.Pass{}, &graph.NodeOptions{Dock: true}).
		AddActor(loopAsyncLock, graph.AcquireMutex{Key: "asyncTasks", FrameLocal: true}, &graph.NodeOptions{
			Next: []string{loopAsyncRead},
			Keymaps: map[string]map[string]string{
				loopAsyncConcat: {"names": "names"},
			},
		}).
		AddActor(loopAsyncRead, runtime.GetCargo{Key: "asyncTasks"}, &graph.NodeOptions{
			Next: []string{loopAsyncConcat},
			Keymaps: map[string]map[string]string{
				loopAsyncConcat: {"value": "existing", "exists": ""},
			},
		}).
		AddActor(loopAsyncConcat, base.ArrayConcat{}, &graph.NodeOptions{
			Next: []string{loopAsyncWrite},
			Keymaps: map[string]map[string]string{
				loopAsyncWrite: {"result": "value"},
			},
		}).
		AddActor(loopAsyncWrite, runtime.SetCargo{Key: "asyncTasks"}, &graph.NodeOptions{
			Next: []string{loopAsyncUnlock},
		}).
		AddActor(loopAsyncUnlock, graph.ReleaseMutex{Key: "asyncTasks", FrameLocal: true}, nil).
		AddActor(loopAsyncCompleteLock, graph.AcquireMutex{Key: "asyncTasks", FrameLocal: true}, &graph.NodeOptions{
			Next: []string{loopAsyncNames},
			Keymaps: map[string]map[string]string{
				loopAsyncOkText:      {"name": "name", "toolCall": ""},
				loopAsyncFailText:    {"name": "name", "toolCall": ""},
				loopAsyncRemoveWhere: {"name": "$", "toolCall": ""},
			},
		}).
		AddActor(loopAsyncNames, runtime.GetPromise{}, &graph.NodeOptions{
			Next: []string{loopAsyncStatus},
			Keymaps: map[string]map[string]string{
				loopAsyncStatus:   {"status": "left", "id": "", "result": "", "error": ""},
				loopAsyncOkBody:   {"result": "object", "id": "", "status": "", "error": ""},
				loopAsyncFailText: {"error": "why", "id": "", "status": "", "result": ""},
			},
		}).
		AddActor(loopAsyncStatus, base.Equal{Right: "completed"}, &graph.NodeOptions{
			Next: []string{loopAsyncBranch},
			Keymaps: map[string]map[string]string{
				loopAsyncBranch: {"result": "value"},
			},
		}).
		AddRouter(loopAsyncBranch, base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: loopAsyncOkText, Payload: map[string]*objects.Value{}},
				{Target: loopAsyncOkBody, Payload: map[string]*objects.Value{}},
			},
			"false": {{Target: loopAsyncFailText, Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{loopAsyncOkText, loopAsyncOkBody, loopAsyncFailText}}).
		AddActor(loopAsyncOkLead, base.Const{Value: "task succeeded: "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncOkText: {"value": "lead"},
			},
		}).
		AddActor(loopAsyncFailLead, base.Const{Value: "task failed: "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncFailText: {"value": "lead"},
			},
		}).
		AddActor(loopAsyncFailSep, base.Const{Value: ": "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncFailText: {"value": "tail"},
			},
		}).
		AddActor(loopAsyncOkText, base.StringConcat{}, &graph.NodeOptions{
			Next: []string{loopAsyncOkPart},
			Keymaps: map[string]map[string]string{
				loopAsyncOkPart: {"result": "content"},
			},
		}).
		AddActor(loopAsyncFailText, base.StringConcat{}, &graph.NodeOptions{
			Next: []string{loopAsyncFailPart},
			Keymaps: map[string]map[string]string{
				loopAsyncFailPart: {"result": "content"},
			},
		}).
		AddActor(loopAsyncOkPart, ai.PartFromFields{Type: spec.TextMessage}, &graph.NodeOptions{
			Next: []string{loopAsyncOkWrap},
		}).
		AddActor(loopAsyncFailPart, ai.PartFromFields{Type: spec.TextMessage}, &graph.NodeOptions{
			Next: []string{loopAsyncFailWrap},
		}).
		AddActor(loopAsyncOkWrap, base.ArrayFrom{}, &graph.NodeOptions{
			Next: []string{loopAsyncOkJoin},
			Keymaps: map[string]map[string]string{
				loopAsyncOkJoin: {"result": "lead", "keys": ""},
			},
		}).
		AddActor(loopAsyncFailWrap, base.ArrayFrom{}, &graph.NodeOptions{
			Next: []string{loopAsyncFailGate},
			Keymaps: map[string]map[string]string{
				loopAsyncFailGate: {"result": "parts", "keys": ""},
			},
		}).
		AddActor(loopAsyncOkBody, base.ObjectGetField{Key: "parts"}, &graph.NodeOptions{
			Next: []string{loopAsyncOkJoin},
			Keymaps: map[string]map[string]string{
				loopAsyncOkJoin: {"result": "tail"},
			},
		}).
		AddActor(loopAsyncOkJoin, base.ArrayConcat{}, &graph.NodeOptions{
			Next: []string{loopAsyncOkGate},
			Keymaps: map[string]map[string]string{
				loopAsyncOkGate: {"result": "parts"},
			},
		}).
		AddRouter(loopAsyncOkGate, base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: loopAsyncParts}},
		}}, &graph.NodeOptions{Next: []string{loopAsyncParts}}).
		AddRouter(loopAsyncFailGate, base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: loopAsyncParts}},
		}}, &graph.NodeOptions{Next: []string{loopAsyncParts}}).
		AddActor(loopAsyncParts, base.Pass{}, &graph.NodeOptions{
			Next: []string{loopAsyncMessage},
		}).
		AddActor(loopAsyncMessage, ai.MessageFromFields{Role: spec.RoleUser}, &graph.NodeOptions{
			Next: []string{loopAsyncMailBody},
		}).
		AddActor(loopAsyncMailBody, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{loopAsyncMailObject},
			Keymaps: map[string]map[string]string{
				loopAsyncMailObject: {"result": "body"},
			},
		}).
		AddActor(loopAsyncMailType, base.Const{Value: "message"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncMailObject: {"value": "type"},
			},
		}).
		AddActor(loopAsyncMailObject, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{loopAsyncMailList},
			Keymaps: map[string]map[string]string{
				loopAsyncMailList: {"result": "mail"},
			},
		}).
		AddActor(loopAsyncMailList, base.ArrayFrom{}, &graph.NodeOptions{
			Next: []string{loopAsyncMails},
			Keymaps: map[string]map[string]string{
				loopAsyncMails: {"result": "objects", "keys": ""},
			},
		}).
		AddActor(loopAsyncMails, runtime.MailsFromObjects{}, &graph.NodeOptions{
			Next: []string{loopAsyncPost},
			Keymaps: map[string]map[string]string{
				loopAsyncPost: {"mails": "mails"},
			},
		}).
		AddActor(loopAsyncFrame, runtime.GetRuntimeInfo{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncFrameId: {"frameInfo": "object", "opId": "", "nodeName": ""},
			},
		}).
		AddActor(loopAsyncFrameId, base.ObjectGetField{Key: "id"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncPost: {"result": "frameId"},
			},
		}).
		AddActor(loopAsyncPost, runtime.PostMail{}, &graph.NodeOptions{
			Next: []string{loopAsyncRemoveRead},
		}).
		AddActor(loopAsyncRemoveRead, runtime.GetCargo{Key: "asyncTasks"}, &graph.NodeOptions{
			Next: []string{loopAsyncRemoveFind},
			Keymaps: map[string]map[string]string{
				loopAsyncRemoveFind: {"value": "array", "exists": ""},
				loopAsyncRemove:     {"value": "array", "exists": ""},
			},
		}).
		AddActor(loopAsyncRemoveWhere, base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopAsyncRemoveFind: {"result": "where"},
			},
		}).
		AddActor(loopAsyncRemoveFind, base.ArrayFindWhere{}, &graph.NodeOptions{
			Next: []string{loopAsyncRemove},
			Keymaps: map[string]map[string]string{
				loopAsyncRemove: {"index": "index", "result": "", "found": ""},
			},
		}).
		AddActor(loopAsyncRemove, base.ArrayDeleteItem{}, &graph.NodeOptions{
			Next: []string{loopAsyncRemoveWrite},
			Keymaps: map[string]map[string]string{
				loopAsyncRemoveWrite: {"result": "value"},
			},
		}).
		AddActor(loopAsyncRemoveWrite, runtime.SetCargo{Key: "asyncTasks"}, &graph.NodeOptions{
			Next: []string{loopAsyncCompleteUnlock},
		}).
		AddActor(loopAsyncCompleteUnlock, graph.ReleaseMutex{Key: "asyncTasks", FrameLocal: true}, nil).
		AddResource("functionTools", ai.ToolDefs{Tools: func() map[string]spec.Tool {
			if cfg.FunctionTools == nil {
				return nil
			}
			return cfg.FunctionTools()
		}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopLLM: {"toolDefsKey": "toolDefsKey"},
			},
		}).
		AddResource("tools", ai.Tools{Tools: func() map[string]spec.Tool {
			if cfg.FunctionTools == nil {
				return nil
			}
			return cfg.FunctionTools()
		}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopToolCall: {"toolKey": "toolKey"},
			},
		}).
		AddActor("spawnAgentDef", ai.SpawnAgentToolDef{Name: spawnAgentName}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "value"},
			},
		}).
		AddActor("askUserQuestionsDef", ai.AskUserQuestionsToolDef{Name: askUserQuestions}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "askUserQuestions"},
			},
		}).
		AddActor("readFileDef", ai.ReadFileToolDef{Name: readFile}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "readFile"},
			},
		}).
		AddActor("writeFileDef", ai.WriteFileToolDef{Name: writeFile}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "writeFile"},
			},
		}).
		AddActor("editFileDef", ai.EditFileToolDef{Name: editFile}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "editFile"},
			},
		}).
		AddActor("localBashDef", ai.LocalBashToolDef{Name: localBash}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "localBash"},
			},
		}).
		AddActor("webFetchDef", ai.WebFetchToolDef{Name: webFetch}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "webFetch"},
			},
		}).
		AddActor("tavilySearchDef", ai.TavilySearchToolDef{Name: tavilySearch}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "tavilySearch"},
			},
		}).
		AddActor("skillDef", ai.SkillToolDef{Name: skill}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"agentToolDefs": {"toolDef": "skill"},
			},
		}).
		AddActor("agentToolDefs", base.ArrayAppendItem{Array: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopLLM: {"result": "tools"},
			},
		}).
		AddActor(mainAgentName, base.Const{Value: "mainAgent"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopTrigger: {"value": "agentName"},
			},
		}).
		AddActor(agentInput, base.InputPick{Keys: []string{"messages", "allowedTools", "pwd", "task"}}, &graph.NodeOptions{
			Next: []string{pwdAbs, loopTrigger},
			Keymaps: map[string]map[string]string{
				pwdAbs:       {"pwd": "path"},
				loopTrigger:  {"messages": "", "task": "task"},
				messageMerge: {"messages": "incoming", "allowedTools": "", "pwd": "", "task": ""},
			},
		}).
		AddActor(savedMessages, runtime.GetOneShared{Key: "messages"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				savedOrEmpty: {"value": "current", "exists": ""},
			},
		}).
		AddActor(emptyMessages, base.Const{Value: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				savedOrEmpty: {"value": "fallback"},
			},
		}).
		AddActor(savedOrEmpty, base.ValueOr{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				messageMerge: {"result": "history"},
			},
		}).
		AddActor(messageMerge, base.ArrayConcat{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopTrigger: {"result": "messages"},
			},
		}).
		AddActor(pwdAbs, base.PathAbs{}, &graph.NodeOptions{
			Next: []string{agentRoots, setPwd},
			Keymaps: map[string]map[string]string{
				agentRoots: {"result": "pwd"},
				setPwd:     {"result": "value"},
			},
		}).
		AddActor(agentRoots, base.ArrayAppendItem{Array: cfg.SkillRoots}, &graph.NodeOptions{
			Next: []string{setRoots},
			Keymaps: map[string]map[string]string{
				setRoots: {"result": "value"},
			},
		}).
		AddActor(setPwd, runtime.SetShared{Key: "agentPwd"}, &graph.NodeOptions{Next: []string{loopTrigger}}).
		AddActor(setRoots, runtime.SetShared{Key: "agentRoots"}, &graph.NodeOptions{Next: []string{loopTrigger}}).
		// pwd 先和 "Working directory: " 拼成一行。skill 目录文本是另一段。两段按字段名收成数组，再用 \n\n 拼成 LLMCaller 这一次的 prompt，接在模型原来的 prompt 后面，不进入 messages。再加一段就是往数组多接一个输入。
		// pwd is first joined with "Working directory: " into one line. The skill catalog text is another section. The sections are packed into an array in field-name order, then joined with \n\n into this LLMCaller call's prompt, which is appended after the model's prompt. It does not enter messages. Another section is another input on the array.
		AddActor(pwdRead, runtime.GetOneShared{Key: "agentPwd"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"pwdLine": {"value": "pwd", "exists": ""},
			},
		}).
		AddActor("pwdLabel", base.Const{Value: "Working directory: "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"pwdLine": {"value": "label"},
			},
		}).
		AddActor("pwdLine", base.StringConcat{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"promptParts": {"result": "pwdLine"},
			},
		}).
		AddActor("skillCatalog", ai.SkillCatalog{Roots: cfg.SkillRoots}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"promptParts": {"catalog": "skillLine"},
			},
		}).
		AddActor("promptSep", base.Const{Value: "\n\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"promptJoin": {"value": "separator"},
			},
		}).
		AddActor("promptParts", base.ArrayFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"promptJoin": {"result": "values", "keys": ""},
			},
		}).
		AddActor("promptJoin", base.StringJoin{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				loopPromptMix: {"result": "base"},
			},
		}).
		SetEntry(agentInput, nil).
		SetExit(loopPromiseOutput, nil).
		AddGraphActor("agentNotBlankName", func() (*graph.Graph, error) { return notBlankName, nil }, nil).
		AddGraphActor("agentNameOf", func() (*graph.Graph, error) { return nameOf, nil }, nil).
		AddGraphActor("agentFromName", func() (*graph.Graph, error) { return fromName, nil }, nil).
		AddGraphActor("agentReplyName", func() (*graph.Graph, error) { return replyName, nil }, nil).
		AddGraphActor("agentNotBlankString", func() (*graph.Graph, error) { return notBlankString, nil }, nil).
		AddGraphActor("agentFamilyLine", func() (*graph.Graph, error) { return familyLine, nil }, nil).
		AddActor("loopTaskInfo", runtime.GetRuntimeInfo{}, &graph.NodeOptions{
			Next: []string{"loopTaskName", "loopTaskID", "loopTaskParent", "loopSelfDes"},
			Keymaps: map[string]map[string]string{
				"loopTaskName":   {"frameInfo": "object"},
				"loopTaskID":     {"frameInfo": "object"},
				"loopTaskParent": {"frameInfo": "object"},
				"loopSelfDes":    {"frameInfo": "object"},
			},
		}).
		AddActor("loopTaskName", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"result": "b"}},
		}).
		AddActor("loopTaskID", base.ObjectGetField{Key: "id"}, &graph.NodeOptions{
			Next: []string{"childWhere", "sibSelfWhere"},
			Keymaps: map[string]map[string]string{
				"childWhere":   {"result": "parentId"},
				"sibSelfWhere": {"result": "id"},
			},
		}).
		AddActor("loopTaskParent", base.ObjectGetField{Key: "parentId"}, &graph.NodeOptions{
			Next: []string{"parentWhere", "sibWhere"},
			Keymaps: map[string]map[string]string{
				"parentWhere": {"result": "id"},
				"sibWhere":    {"result": "parentId"},
			},
		}).
		AddActor("loopSelfDes", base.ObjectGetField{Key: "des"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"result": "d"}},
		}).
		AddActor("youAre", base.Const{Value: "\n\nRunning agents\nYou are "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"value": "a"}},
		}).
		AddActor("youTask", base.Const{Value: ". Task: "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"loopFamilyText": {"value": "c"},
				"parentLine":     {"value": "c"},
			},
		}).
		AddActor("parentLabel", base.Const{Value: "\nParent:"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"value": "e"}},
		}).
		AddActor("sibLabel", base.Const{Value: "\nSiblings:"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"value": "g"}},
		}).
		AddActor("childLabel", base.Const{Value: "\nChildren:"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"value": "i"}},
		}).
		AddActor("familyTail", base.Const{Value: "\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"value": "k"}},
		}).
		AddActor("noneWord", base.Const{Value: " none"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"parentNone": {"value": "a"},
				"sibNone":    {"value": "a"},
				"childNone":  {"value": "a"},
			},
		}).
		AddActor("nlLead", base.Const{Value: "\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"sibWrap":   {"value": "a"},
				"childWrap": {"value": "a"},
			},
		}).
		AddActor("nlTail", base.Const{Value: "\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"sibWrap":   {"value": "c"},
				"childWrap": {"value": "c"},
			},
		}).
		AddActor("parentGap", base.Const{Value: " "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"parentLine": {"value": "a"}},
		}).
		AddActor("loopListFrames", runtime.ListFrames{}, &graph.NodeOptions{
			Next:    []string{"loopLoopOnly"},
			Keymaps: map[string]map[string]string{"loopLoopOnly": {"frames": "array"}},
		}).
		AddActor("loopLoopOnly", base.ArrayFilterWhere{Where: map[string]any{"dock": agentLoopDock, "status": 1}}, &graph.NodeOptions{
			Next:    []string{"loopNamedFrames"},
			Keymaps: map[string]map[string]string{"loopNamedFrames": {"result": "array"}},
		}).
		AddActor("loopNamedFrames", base.ArrayFilter{Predicate: "agentNotBlankName"}, &graph.NodeOptions{
			Next: []string{"parentFrames", "sibFrames", "childFrames"},
			Keymaps: map[string]map[string]string{
				"parentFrames": {"result": "array"},
				"sibFrames":    {"result": "array"},
				"childFrames":  {"result": "array"},
			},
		}).
		AddActor("parentWhere", base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"parentFrames": {"result": "where"}},
		}).
		AddActor("parentFrames", base.ArrayFilterWhere{}, &graph.NodeOptions{
			Next: []string{"parentEmpty"},
			Keymaps: map[string]map[string]string{
				"parentEmpty": {"result": "value"},
				"parentItem":  {"result": "array"},
			},
		}).
		AddActor("parentEmpty", base.ArrayEmpty{}, &graph.NodeOptions{
			Next:    []string{"parentRouter"},
			Keymaps: map[string]map[string]string{"parentRouter": {"result": "value"}},
		}).
		AddRouter("parentRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: "parentNone", Payload: map[string]*objects.Value{}}},
			"false": {{Target: "parentItem", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{"parentNone", "parentItem"}}).
		AddActor("parentNone", base.StringConcat{}, &graph.NodeOptions{Next: []string{"parentNoneMeet"}}).
		AddActor("parentItem", base.ArrayGetItem{}, &graph.NodeOptions{
			Next: []string{"parentName"},
			Keymaps: map[string]map[string]string{
				"parentName": {"result": "object"},
				"parentDes":  {"result": "object"},
			},
		}).
		AddActor("parentName", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Next:    []string{"parentDes"},
			Keymaps: map[string]map[string]string{"parentLine": {"result": "b"}},
		}).
		AddActor("parentDes", base.ObjectGetField{Key: "des"}, &graph.NodeOptions{
			Next:    []string{"parentLine"},
			Keymaps: map[string]map[string]string{"parentLine": {"result": "d"}},
		}).
		AddActor("parentLine", base.StringConcat{}, &graph.NodeOptions{Next: []string{"parentLineMeet"}}).
		AddActor("parentText", base.Pass{}, &graph.NodeOptions{
			Next:    []string{"loopFamilyText"},
			Keymaps: map[string]map[string]string{"loopFamilyText": {"result": "f"}},
		}).
		AddActor("sibWhere", base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sibFrames": {"result": "where"}},
		}).
		AddActor("sibFrames", base.ArrayFilterWhere{}, &graph.NodeOptions{
			Next: []string{"sibFind"},
			Keymaps: map[string]map[string]string{
				"sibFind": {"result": "array"},
				"sibDrop": {"result": "array"},
			},
		}).
		AddActor("sibSelfWhere", base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sibFind": {"result": "where"}},
		}).
		AddActor("sibFind", base.ArrayFindWhere{}, &graph.NodeOptions{
			Next: []string{"sibDrop"},
			Keymaps: map[string]map[string]string{
				"sibDrop": {"index": "index", "result": "", "found": ""},
			},
		}).
		AddActor("sibDrop", base.ArrayDeleteItem{}, &graph.NodeOptions{
			Next: []string{"sibEmpty"},
			Keymaps: map[string]map[string]string{
				"sibEmpty": {"result": "value"},
				"sibMap":   {"result": "array"},
			},
		}).
		AddActor("childWhere", base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"childFrames": {"result": "where"}},
		}).
		AddActor("childFrames", base.ArrayFilterWhere{}, &graph.NodeOptions{
			Next: []string{"childEmpty"},
			Keymaps: map[string]map[string]string{
				"childEmpty": {"result": "value"},
				"childMap":   {"result": "array"},
			},
		}).
		// 空名单是 " none"。有人时每行是 "- name: des"，整段前后各有一个换行。
		// An empty list is " none". Otherwise each line is "- name: des", with a newline before and after the section.
		AddActor("sibEmpty", base.ArrayEmpty{}, &graph.NodeOptions{
			Next:    []string{"sibRouter"},
			Keymaps: map[string]map[string]string{"sibRouter": {"result": "value"}},
		}).
		AddRouter("sibRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: "sibNone", Payload: map[string]*objects.Value{}}},
			"false": {{Target: "sibMap", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{"sibNone", "sibMap"}}).
		AddActor("sibNone", base.StringConcat{}, &graph.NodeOptions{Next: []string{"sibNoneMeet"}}).
		AddActor("sibMap", base.ArrayMap{Mapper: "agentFamilyLine"}, &graph.NodeOptions{
			Next:    []string{"sibJoin"},
			Keymaps: map[string]map[string]string{"sibJoin": {"result": "values"}},
		}).
		AddActor("sibJoin", base.StringJoin{Separator: "\n"}, &graph.NodeOptions{
			Next:    []string{"sibWrap"},
			Keymaps: map[string]map[string]string{"sibWrap": {"result": "b"}},
		}).
		AddActor("sibWrap", base.StringConcat{}, &graph.NodeOptions{Next: []string{"sibWrapMeet"}}).
		AddActor("sibText", base.Pass{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"result": "h"}},
		}).
		AddRouter("sibNoneMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "sibText"}},
		}}, &graph.NodeOptions{Next: []string{"sibText"}, Keymaps: map[string]map[string]string{"sibText": map[string]string{"result": "result"}}}).
		AddRouter("sibWrapMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "sibText"}},
		}}, &graph.NodeOptions{Next: []string{"sibText"}, Keymaps: map[string]map[string]string{"sibText": map[string]string{"result": "result"}}}).
		AddActor("childEmpty", base.ArrayEmpty{}, &graph.NodeOptions{
			Next:    []string{"childRouter"},
			Keymaps: map[string]map[string]string{"childRouter": {"result": "value"}},
		}).
		AddRouter("childRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: "childNone", Payload: map[string]*objects.Value{}}},
			"false": {{Target: "childMap", Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{"childNone", "childMap"}}).
		AddActor("childNone", base.StringConcat{}, &graph.NodeOptions{Next: []string{"childNoneMeet"}}).
		AddActor("childMap", base.ArrayMap{Mapper: "agentFamilyLine"}, &graph.NodeOptions{
			Next:    []string{"childJoin"},
			Keymaps: map[string]map[string]string{"childJoin": {"result": "values"}},
		}).
		AddActor("childJoin", base.StringJoin{Separator: "\n"}, &graph.NodeOptions{
			Next:    []string{"childWrap"},
			Keymaps: map[string]map[string]string{"childWrap": {"result": "b"}},
		}).
		AddActor("childWrap", base.StringConcat{}, &graph.NodeOptions{Next: []string{"childWrapMeet"}}).
		AddActor("childText", base.Pass{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopFamilyText": {"result": "j"}},
		}).
		AddRouter("childNoneMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "childText"}},
		}}, &graph.NodeOptions{Next: []string{"childText"}, Keymaps: map[string]map[string]string{"childText": map[string]string{"result": "result"}}}).
		AddRouter("childWrapMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "childText"}},
		}}, &graph.NodeOptions{Next: []string{"childText"}, Keymaps: map[string]map[string]string{"childText": map[string]string{"result": "result"}}}).
		// 汇合用条件边。join 不能再靠普通边或 keymap 依赖没选中的分支，否则那个分支会被反向拉起。
		// The join uses a condition edge. It must not depend on an untaken branch by a common edge or a keymap, or that branch is reverse-fired.
		AddRouter("parentNoneMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "parentText"}},
		}}, &graph.NodeOptions{Next: []string{"parentText"}, Keymaps: map[string]map[string]string{"parentText": map[string]string{"result": "result"}}}).
		AddRouter("parentLineMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "parentText"}},
		}}, &graph.NodeOptions{Next: []string{"parentText"}, Keymaps: map[string]map[string]string{"parentText": map[string]string{"result": "result"}}}).
		AddActor("loopFamilyText", base.StringConcat{}, &graph.NodeOptions{
			Next:    []string{"loopPromptMix"},
			Keymaps: map[string]map[string]string{"loopPromptMix": {"result": "family"}},
		}).
		AddActor("loopPromptMix", base.StringConcat{}, &graph.NodeOptions{
			Next:    []string{"loopLLM"},
			Keymaps: map[string]map[string]string{"loopLLM": {"result": "prompt"}},
		}).
		AddActor("sendAgentDef", ai.ToolDefFromObject{Object: map[string]any{
			"name":        "sendAgent",
			"description": "Send a message to a running agent by name. The message waits until that agent's current model call finishes. reply true keeps this turn open until a later message from that agent arrives, or until that agent is no longer running. reply false returns after the message is posted.",
			"inputSchema": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"description":          "A message to another agent",
				"required":             []any{"name", "text"},
				"properties": map[string]any{
					"name":  map[string]any{"type": "string", "description": "Name of the running agent that receives the message"},
					"text":  map[string]any{"type": "string", "description": "Message text"},
					"reply": map[string]any{"type": "boolean", "description": "When true, keep this turn open until that agent sends a message or stops", "default": false},
				},
			},
		}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{"agentToolDefs": {"toolDef": "sendAgent"}}}).
		AddActor("sendAgent", base.Pass{}, &graph.NodeOptions{
			Dock: true,
			Next: []string{"sendInfo"},
			Keymaps: map[string]map[string]string{
				"sendPart":      {"text": "content"},
				"sendPost":      {"name": "frameId"},
				"sendReplyBody": {"name": "name"},
				"sendReplyPick": {"reply": "value"},
				"sendNotePick":  {"reply": "value"},
			},
		}).
		AddActor("sendInfo", runtime.GetRuntimeInfo{}, &graph.NodeOptions{
			Next: []string{"sendParent"},
			Keymaps: map[string]map[string]string{
				"sendParent": {"frameInfo": "object"},
			},
		}).
		AddActor("sendParent", base.ObjectGetField{Key: "parentId"}, &graph.NodeOptions{
			Next: []string{"sendWhere"},
			Keymaps: map[string]map[string]string{
				"sendWhere":     {"result": "value"},
				"sendReplyPost": {"result": "frameId"},
			},
		}).
		AddActor("sendWhere", base.ObjectSetField{Object: map[string]any{"dock": agentLoopDock, "status": 1}, Key: "id"}, &graph.NodeOptions{
			Next:    []string{"sendFind"},
			Keymaps: map[string]map[string]string{"sendFind": {"result": "where"}},
		}).
		AddActor("sendFrames", runtime.ListFrames{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendFind": {"frames": "array"}},
		}).
		AddActor("sendFind", base.ArrayFindWhere{}, &graph.NodeOptions{
			Next: []string{"sendFrom"},
			Keymaps: map[string]map[string]string{
				"sendFrom": {"result": "object", "index": "", "found": ""},
			},
		}).
		AddActor("sendFrom", base.ObjectGetField{Key: "name"}, &graph.NodeOptions{
			Next: []string{"sendNotePick"},
			Keymaps: map[string]map[string]string{
				"sendBody":     {"result": "from"},
				"sendFromLine": {"result": "b"},
				"sendAskLine":  {"result": "b"},
			},
		}).
		AddActor("sendFromWord", base.Const{Value: "From "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendFromLine": {"value": "a"}},
		}).
		AddActor("sendFromStop", base.Const{Value: "."}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendFromLine": {"value": "c"}},
		}).
		AddActor("sendFromLine", base.StringConcat{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				"sendFromMeet": {"result": "value"},
				"sendNote":     {"result": "a"},
			},
		}).
		AddActor("sendAskWord", base.Const{Value: "You must reply with sendAgent to "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendAskLine": {"value": "a"}},
		}).
		AddActor("sendAskStop", base.Const{Value: "."}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendAskLine": {"value": "c"}},
		}).
		AddActor("sendAskLine", base.StringConcat{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendNote": {"result": "c"}},
		}).
		AddActor("sendNoteGap", base.Const{Value: " "}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendNote": {"value": "b"}},
		}).
		AddActor("sendNote", base.StringConcat{}, &graph.NodeOptions{Next: []string{"sendNoteMeet"}}).
		AddRouter("sendNotePick", base.BoolRouter{Value: false, Branches: map[string][]graph.Route{
			"true":  {{Target: "sendNote", Payload: empty}},
			"false": {{Target: "sendFromMeet", Payload: empty}},
		}}, &graph.NodeOptions{Next: []string{"sendNote", "sendFromMeet"}}).
		AddRouter("sendFromMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "sendFromPart"}},
		}}, &graph.NodeOptions{
			Next:    []string{"sendFromPart"},
			Keymaps: map[string]map[string]string{"sendFromPart": {"value": "content"}},
		}).
		AddRouter("sendNoteMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "sendFromPart"}},
		}}, &graph.NodeOptions{
			Next:    []string{"sendFromPart"},
			Keymaps: map[string]map[string]string{"sendFromPart": {"result": "content"}},
		}).
		AddActor("sendFromPart", ai.PartFromFields{Type: "text"}, &graph.NodeOptions{
			Next: []string{"sendBody"},
			// sendParts 按字段名排序，from 在 part 前面。
			Keymaps: map[string]map[string]string{"sendParts": {"part": "from"}},
		}).
		AddActor("sendPart", ai.PartFromFields{Type: "text"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendParts": {"part": "part"}},
		}).
		AddActor("sendParts", base.ArrayFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendMessage": {"result": "parts", "keys": ""}},
		}).
		AddActor("sendMessage", ai.MessageFromFields{Role: "user"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendBody": {"message": "message"}},
		}).
		AddActor("sendBody", base.ObjectFrom{}, &graph.NodeOptions{
			Next:    []string{"sendMail"},
			Keymaps: map[string]map[string]string{"sendMail": {"result": "body"}},
		}).
		AddActor("sendType", base.Const{Value: "message"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendMail": {"value": "type"}},
		}).
		AddActor("sendMail", base.ObjectFrom{}, &graph.NodeOptions{
			Next:    []string{"sendList"},
			Keymaps: map[string]map[string]string{"sendList": {"result": "mail"}},
		}).
		AddActor("sendList", base.ArrayFrom{}, &graph.NodeOptions{
			Next:    []string{"sendMails"},
			Keymaps: map[string]map[string]string{"sendMails": {"result": "objects", "keys": ""}},
		}).
		AddActor("sendMails", runtime.MailsFromObjects{}, &graph.NodeOptions{
			Next:    []string{"sendPost"},
			Keymaps: map[string]map[string]string{"sendPost": {"mails": "mails"}},
		}).
		AddActor("sendPost", runtime.PostMail{}, &graph.NodeOptions{Next: []string{"sendReplyPick"}}).
		AddRouter("sendReplyPick", base.BoolRouter{Value: false, Branches: map[string][]graph.Route{
			"true":  {{Target: "sendReplyBody", Payload: empty}},
			"false": {{Target: "sendDone", Payload: empty}},
		}}, &graph.NodeOptions{Next: []string{"sendReplyBody", "sendDone"}}).
		AddActor("sendReplyBody", base.ObjectFrom{}, &graph.NodeOptions{
			Next:    []string{"sendReplyMail"},
			Keymaps: map[string]map[string]string{"sendReplyMail": {"result": "body"}},
		}).
		AddActor("sendReplyType", base.Const{Value: agentWaitMail}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendReplyMail": {"value": "type"}},
		}).
		AddActor("sendReplyMail", base.ObjectFrom{}, &graph.NodeOptions{
			Next:    []string{"sendReplyList"},
			Keymaps: map[string]map[string]string{"sendReplyList": {"result": "mail"}},
		}).
		AddActor("sendReplyList", base.ArrayFrom{}, &graph.NodeOptions{
			Next:    []string{"sendReplyMails"},
			Keymaps: map[string]map[string]string{"sendReplyMails": {"result": "objects", "keys": ""}},
		}).
		AddActor("sendReplyMails", runtime.MailsFromObjects{}, &graph.NodeOptions{
			Next:    []string{"sendReplyPost"},
			Keymaps: map[string]map[string]string{"sendReplyPost": {"mails": "mails"}},
		}).
		AddActor("sendReplyPost", runtime.PostMail{}, &graph.NodeOptions{Next: []string{"sendReplyPostMeet"}}).
		AddActor("sendWord", base.Const{Value: "sent"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendOutPart": {"value": "content"}},
		}).
		AddActor("sendOutPart", ai.PartFromFields{Type: "text"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendOutParts": {"part": "part"}},
		}).
		AddActor("sendOutParts", base.ArrayFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"sendDone": {"result": "parts", "keys": ""}},
		}).
		AddActor("sendDone", base.Pass{}, nil).
		AddRouter("sendReplyPostMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "sendDone"}},
		}}, &graph.NodeOptions{Next: []string{"sendDone"}}).
		AddActor("loopMailWaitTake", runtime.TakeMails{Types: []string{agentWaitMail}, Wait: false}, &graph.NodeOptions{
			Next:    []string{"loopMailWaitObjects"},
			Keymaps: map[string]map[string]string{"loopMailWaitObjects": {"mails": "mails"}},
		}).
		AddActor("loopMailWaitObjects", runtime.ObjectsFromMails{}, &graph.NodeOptions{
			Next:    []string{"loopMailWaitNames"},
			Keymaps: map[string]map[string]string{"loopMailWaitNames": {"objects": "array"}},
		}).
		AddActor("loopMailWaitNames", base.ArrayMap{Mapper: "agentReplyName"}, &graph.NodeOptions{
			Next:    []string{"loopMailWaitKeep"},
			Keymaps: map[string]map[string]string{"loopMailWaitKeep": {"result": "array"}},
		}).
		AddActor("loopMailWaitKeep", base.ArrayFilter{Predicate: "agentNotBlankString"}, &graph.NodeOptions{
			Next:    []string{"loopMailWaitJoin"},
			Keymaps: map[string]map[string]string{"loopMailWaitJoin": {"result": "b"}},
		}).
		AddActor("loopMailWaitFallback", base.Const{Value: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopMailWaitOr": {"value": "fallback"}},
		}).
		AddActor("loopMailWaitOr", base.ValueOr{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopMailWaitJoin": {"result": "a"}},
		}).
		AddActor("loopMailWaitJoin", base.ArrayConcat{}, &graph.NodeOptions{
			Next:    []string{"loopMailDrop"},
			Keymaps: map[string]map[string]string{"loopMailDrop": {"result": "array"}},
		}).
		AddActor("loopMailMap", base.ArrayMap{Mapper: "agentFromName"}, &graph.NodeOptions{
			Next:    []string{"loopMailSenders"},
			Keymaps: map[string]map[string]string{"loopMailSenders": {"result": "array"}},
		}).
		AddActor("loopMailSenders", base.ArrayFilter{Predicate: "agentNotBlankString"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopMailDrop": {"result": "other"}},
		}).
		AddActor("loopMailDrop", base.ArrayDifference{}, &graph.NodeOptions{
			Next:    []string{"loopMailLive"},
			Keymaps: map[string]map[string]string{"loopMailLive": {"result": "array"}},
		}).
		AddActor("loopMailList", runtime.ListFrames{}, &graph.NodeOptions{
			Next:    []string{"loopMailLoop"},
			Keymaps: map[string]map[string]string{"loopMailLoop": {"frames": "array"}},
		}).
		AddActor("loopMailLoop", base.ArrayFilterWhere{Where: map[string]any{"dock": agentLoopDock, "status": 1}}, &graph.NodeOptions{
			Next:    []string{"loopMailNamed"},
			Keymaps: map[string]map[string]string{"loopMailNamed": {"result": "array"}},
		}).
		AddActor("loopMailNamed", base.ArrayFilter{Predicate: "agentNotBlankName"}, &graph.NodeOptions{
			Next:    []string{"loopMailRunNames"},
			Keymaps: map[string]map[string]string{"loopMailRunNames": {"result": "array"}},
		}).
		AddActor("loopMailRunNames", base.ArrayMap{Mapper: "agentNameOf"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{"loopMailLive": {"result": "other"}},
		}).
		AddActor("loopMailLive", base.ArrayIntersection{}, &graph.NodeOptions{
			Next: []string{"loopMailSave"},
			Keymaps: map[string]map[string]string{
				"loopMailSave":   {"result": "value"},
				"loopMailRemain": {"result": "value"},
			},
		}).
		AddRouter("loopMailFromToolMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "loopMailEnter"}},
		}}, &graph.NodeOptions{Next: []string{"loopMailEnter"}}).
		AddRouter("loopMailFromFinalMeet", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "loopMailEnter"}},
		}}, &graph.NodeOptions{Next: []string{"loopMailEnter"}}).
		AddActor("loopMailCargo", runtime.GetCargo{Key: "replyWait"}, &graph.NodeOptions{
			Next: []string{"loopMailWaitTake", "loopMailMap", "loopMailList", "loopMailWaitOr"},
			Keymaps: map[string]map[string]string{
				"loopMailWaitOr": {"value": "current", "exists": ""},
			},
		}).
		AddActor("loopReplySleep", runtime.Sleep{Duration: 1}, &graph.NodeOptions{Next: []string{"loopReplyAgain"}}).
		AddRouter("loopReplyAgain", base.PassRouter{Branches: map[string][]graph.Route{
			"_": {{Target: "loopMailFromFinalMeet"}},
		}}, &graph.NodeOptions{Next: []string{"loopMailFromFinalMeet"}})
	return b.Build(cfg.GraphId)
}
