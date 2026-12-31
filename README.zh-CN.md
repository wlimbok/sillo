# Sillo

[English](README.md)

Sillo 是可嵌入 Go 应用进程的持久化并发图运行时。它为长时间运行的执行提供明确的调度、并发、重试、挂起、检查点与恢复语义。普通 Go 函数、工具和调用方提供的模型调用都可以作为图节点。可用它构建需要这些运行时能力的工作流和 AI Agent。

## 核心能力

- **可组合执行图**：将 Go 代码、模型调用、工具和流程控制组合在同一张图中。
- **并发调度**：运行并发任务和独立 frame，明确管理同步等待与异步执行的生命周期。
- **暂停、恢复与重试**：暂停运行、稍后继续，并按策略重试失败任务。
- **检查点持久化**：提供 `Storer` 后保存运行状态，并在中断后从检查点恢复。
- **子图运行**：嵌套图使用独立 runtime 和 RunId；可查看仍保留的子运行，并按 RunId 向其投递 mail。

## 快速开始

需要 Go 1.25 或更高版本。先从一个 Go 节点开始，再看下一个例子如何接入模型调用。把代码保存为新应用目录中的 `main.go`。如果目录已经属于一个 Go module，跳过 `go mod init`：

```sh
go mod init example.com/sillo-demo

go get github.com/wlimbok/sillo
go run main.go
```

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

func main() {
	g, err := (&graph.Builder{}).
		AddFuncActor("greet", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			name := objects.ValueTo[string](input["name"])
			return map[string]*objects.Value{"message": objects.NewValue("你好，" + name)}, nil
		}, nil).
		SetEntry("greet", nil).
		SetExit("greet", nil).
		Build()
	if err != nil {
		log.Fatal(err)
	}

	err = g.Launch(graph.Config{Input: map[string]*objects.Value{"name": objects.NewValue("Sillo")}}).Range(func(event graph.Event) {
		if event.Name != graph.EndEvent {
			return
		}
		output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		fmt.Println(objects.ValueTo[string](output["message"]))
	})
	if err != nil {
		log.Fatal(err)
	}
}

```

运行结果：

```text
你好，Sillo
```

这是一张只有一个 Go 节点的图。下一个例子会接入模型调用；图构建器也支持工具、重试、并发、挂起与检查点恢复。

## 接入模型

需要调用模型时，可以把 Sillo 的 `LLMCaller` 加成另一个节点。下面使用 OpenAI 适配器；设置 `OPENAI_API_KEY` 和 `OPENAI_MODEL`，保存为 `main.go` 后运行 `go run main.go`：

```sh
export OPENAI_API_KEY="<your-api-key>"
export OPENAI_MODEL="<your-model>"
```

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/wlimbok/sillo/ai/llms"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/ai"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

func main() {
	model := spec.LLMGetter(func() spec.LLM {
		return llms.OpenAI{
			Addr:   "https://api.openai.com/v1/chat/completions",
			ApiKey: os.Getenv("OPENAI_API_KEY"),
		}.WithModel(os.Getenv("OPENAI_MODEL"))
	})
	g, err := (&graph.Builder{}).
		AddFuncActor("prompt", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{
				"messages": objects.NewValue([]spec.Message{{
					Role: spec.RoleUser,
					Parts: []spec.Part{{Type: spec.TextMessage, Content: objects.ValueTo[string](input["text"])}},
				}}),
			}, nil
		}, &graph.NodeOptions{Next: []string{"ask"}}).
		AddActor("ask", ai.LLMCaller{LLM: model}, nil).
		SetEntry("prompt", nil).
		SetExit("ask", nil).
		Build()
	if err != nil {
		log.Fatal(err)
	}
	err = g.Launch(graph.Config{Input: map[string]*objects.Value{
		"text": objects.NewValue("用一句话解释图运行时的作用。"),
	}}).Range(func(event graph.Event) {
		if event.Name != graph.EndEvent {
			return
		}
		output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		message := objects.ValueTo[spec.Message](output["message"])
		for _, part := range message.Parts {
			if part.IsText() {
				fmt.Println(part.Content)
			}
		}
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

`prompt` 节点把输入文本组成用户消息，`ask` 再调用模型。模型由调用方提供；同一张图也可以接入其他 `ai/spec` 实现。

## Agent 示例

`sillo.NewAgent` 是一张可直接使用的 Agent 图，也是一份展示如何组合 Sillo 运行时能力的参考实现。它是示例集成；图运行时才是核心库。需要不同 Agent loop 或执行模型时，可以直接使用图 API 自行搭建。模型通过 `AgentConfig.LLM` 提供。Sillo 带 OpenAI 和 Anthropic 适配器。其他模型实现 `ai/spec`。

```go
agent, err := sillo.NewAgent(sillo.AgentConfig{
	LLM: func() spec.LLM {
		return llms.OpenAI{
			Addr:   "https://api.openai.com/v1/chat/completions",
			ApiKey: os.Getenv("OPENAI_API_KEY"),
		}.WithModel(os.Getenv("OPENAI_MODEL"))
	},
})
```

启动方式和快速开始一样，在 `graph.Config.Input` 里传入 `messages`：

```go
input := map[string]*objects.Value{
	"messages": objects.NewValue([]spec.Message{{
		Role: spec.RoleUser,
		Parts: []spec.Part{{
			Type:    spec.TextMessage,
			Content: userInput,
		}},
	}}),
}
```

图的实现在 [workflow.go](workflow.go)。

![Sillo 内置 Agent 图](example/graphs/new-agent.svg)

这张示例图做这些事：

- 模型和工具调用循环执行，直到模型不再调用工具。
- 可以读写和编辑文件、执行命令、抓取网页、用 Tavily 搜索、加载 skill，以及向用户提问。也可以传入自定义函数工具。文件工具使用这次运行的工作目录和 `SkillRoots`。
- `AsyncTools` 里的工具和 `spawnAgent` 在各自的 frame 里异步执行。主 Agent 继续运行，结果或子 Agent 的消息通过 mail 送回。
- Prompt 会列出仍在运行的父 Agent、兄弟 Agent 和子 Agent。`sendAgent` 向另一个 Agent 投递消息，也可以要求对方回复。
- 配合 `Storer`、稳定的 `GraphId` 和 `ThreadId`，后一次 Launch 可以续上对话。同一 thread 的 Launch 要由调用方串行执行。

## 重试和恢复

模型示例演示了一次成功调用。一次运行还得扛住任务失败和中途停下。这个程序不调用模型。`work` 第一次失败，图按策略重试。接着 `pause` 把这次运行挂起，`Storer` 留下检查点。第二次 Launch 从该检查点继续。

把它存成 `resume.go`，在快速开始那个模块里运行 `go run resume.go`。

```go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync/atomic"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
	"github.com/wlimbok/sillo/storer"
)

func main() {
	var calls atomic.Int32
	g, err := (&graph.Builder{}).
		SetPolicy(graph.Policy{Retry: &graph.RetryPolicy{MaxAttempts: 1}}).
		AddFuncActor("work", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			if calls.Add(1) == 1 {
				return nil, errors.New("temporary failure")
			}
			return map[string]*objects.Value{"value": objects.NewValue("recovered")}, nil
		}, &graph.NodeOptions{Next: []string{"pause"}}).
		AddFuncActor("pause", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			sp := graph.GetSpirit(ctx)
			if resume := sp.ResumeValue(); resume != nil {
				return resume, nil
			}
			sp.Suspend(input)
			return nil, nil
		}, nil).
		SetEntry("work", nil).
		SetExit("pause", nil).
		Build("resume-demo")
	if err != nil {
		log.Fatal(err)
	}

	store := storer.NewMemory()
	const thread = "resume-demo"
	var checkpointID, taskID, status string
	var retries int
	if err := g.Launch(graph.Config{Storer: store, ThreadId: thread}).Range(func(event graph.Event) {
		printEvent(event)
		switch event.Name {
		case graph.RetryEvent:
			retries++
		case graph.StoreEvent:
			if id := objects.ValueTo[string](event.Data["checkpointId"]); id != "" {
				checkpointID = id
			}
		case graph.SuspendEvent:
			for id := range event.Data {
				taskID = id
			}
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		log.Fatal(err)
	}
	if status != graph.RuntimeStatusSuspended || checkpointID == "" || taskID == "" {
		log.Fatalf("first launch: status=%s checkpoint=%s task=%s", status, checkpointID, taskID)
	}
	fmt.Printf("retried %d time, checkpoint %s\n", retries, checkpointID)

	if err := g.Launch(graph.Config{
		Storer:       store,
		ThreadId:     thread,
		CheckpointId: checkpointID,
		ResumeInput: map[string]map[string]*objects.Value{
			taskID: {"value": objects.NewValue("resumed")},
		},
	}).Range(func(event graph.Event) {
		printEvent(event)
		switch event.Name {
		case graph.EndEvent:
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			fmt.Println(objects.ValueTo[string](output["value"]))
		case graph.EofEvent:
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		log.Fatal(err)
	}
	if status != graph.RuntimeStatusCompleted {
		log.Fatalf("resume status: %s", status)
	}
}

func printEvent(event graph.Event) {
	data, _ := json.Marshal(event.Data)
	meta, _ := json.Marshal(event.Meta)
	fmt.Printf("%s data=%s meta=%s\n", event.Name, data, meta)
}
```

两次 Launch 都会打印每一个事件。第一次随后打印一次重试和一个检查点 id。第二次打印 `resumed`。

## 事件

一次运行就是一条事件流。上面的示例会把每个事件随发生打印出来：名字是发生了什么，`data` 是内容，`meta` 是位置。任务事件带 `_task_id`、`_op_id`、`_frame` 和 `_executor`，一行就能对上哪一次尝试、哪一个逻辑操作、哪一个 frame。这就是调试记录，没有另外的追踪器。

- `__LAUNCH__` 开始这次运行。
- `__START__` 打开它可见的生命周期。恢复同一个 runtime 不会再发一次。
- `__TASKSTART__` 开始一次任务尝试。`__TASKEND__` 结束这次尝试。
- `__RETRY__` 表示这次失败按策略又排了一次。
- `__NODEERROR__` 是节点失败。`data` 里有 `executor` 和 `message`。
- `__ERROR__` 是运行失败。
- `__SUSPEND__` 表示运行停在半路。
- `__IDLE__` 表示要等信，现在没有能跑的任务。
- `__CANCEL__` 表示运行被取消。
- `__STORE__` 表示检查点已经写入。`checkpointId` 在 `data` 里。
- `__SHARE__` 是共享状态的一次写入。`__RACK__` 是当前 frame 的 cargo 的一次写入。两者都带 `values` 和 `updates`。
- `__TAKEMAILS__` 表示一个任务取走了信。`types` 和 `ids` 列出取走的内容。
- 以 `__CUSTOM__` 开头的名字是调用方发出的。
- `__END__` 表示正常走完。挂起、空闲、失败和取消都不发它。
- `__EOF__` 结束这条事件流。`data` 里有最终 `status`。

字段细节见 [graph/runtime.cn.md](graph/runtime.cn.md)。

## IR JSON

IR JSON 是一张 Sillo 图的可序列化形式。它只描述怎么把图搭出来，不包括启动时的 slot、存储、thread id、检查点，也不包括一次运行的输入。`ir.NewBuiltin().CompileJSON` 校验这份文件并编译成图。格式见 [IR 使用说明](ir/guide.cn.md)。

## 命令行

[sillo-cli](https://github.com/wlimbok/sillo-cli) 从命令行运行这份文件。命令名是 `sillo`。它不另加运行时行为。安装不需要 Go。

## 深入阅读

- [Graph runtime 执行语义](graph/runtime.cn.md)
- [更多图示和 SVG](example/graphs/)

