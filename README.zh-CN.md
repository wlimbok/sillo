# Sillo

[English](README.md)

Sillo 是面向 Go 应用的有状态图运行时。它将普通 Go 逻辑和 AI 调用组合成工作流，并提供并发调度、重试、暂停、检查点与恢复能力。模型由调用方提供。

## 核心能力

- **可组合执行图**：将 Go 代码、模型调用、工具和流程控制组合在同一张图中。
- **并发调度**：运行并发任务和独立 frame，明确管理同步等待与异步执行的生命周期。
- **暂停、恢复与重试**：暂停运行、稍后继续，并按策略重试失败任务。
- **检查点持久化**：提供 `Storer` 后保存运行状态，并在中断后从检查点恢复。
- **子图运行**：嵌套图使用独立 runtime 和 RunId；可查看仍保留的子运行，并按 RunId 向其投递 mail。

## 快速开始

需要 Go 1.25 或更高版本。把下面代码保存为新应用目录中的 `main.go`。在新目录中执行这些命令；如果目录已经属于一个 Go module，跳过 `go mod init`：

```sh
go mod init example.com/sillo-demo

go get github.com/wlimbok/sillo
export OPENAI_API_KEY="<your-api-key>"
export OPENAI_MODEL="<your-model>"
go run main.go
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
	userInput := "用一句话解释图运行时的作用。"
	model := spec.LLMGetter(func() spec.LLM {
		return llms.OpenAI{
			Addr:   "https://api.openai.com/v1/chat/completions",
			ApiKey: os.Getenv("OPENAI_API_KEY"),
		}.WithModel(os.Getenv("OPENAI_MODEL"))
	})

	g, err := (&graph.Builder{}).
		AddFuncActor("prompt", func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			text := objects.ValueTo[string](input["text"])
			return map[string]*objects.Value{
				"messages": objects.NewValue([]spec.Message{{
					Role: spec.RoleUser,
					Parts: []spec.Part{{
						Type:    spec.TextMessage,
						Content: text,
					}},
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

	input := map[string]*objects.Value{
		"text": objects.NewValue(userInput),
	}

	err = g.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		if event.Name != graph.EndEvent {
			return
		}
		output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		message := objects.ValueTo[spec.Message](output["message"])
		for _, part := range message.Parts {
			if part.IsText() {
				fmt.Print(part.Content)
			}
		}
		fmt.Println()
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

![快速开始的图](example/graphs/quick_start.svg)

示例 prompt 在 `main` 里设置。`prompt` 节点把这段文本组成用户消息，`ask` 调用模型。把 `userInput` 换成应用收到的文本即可。

## 内置 Agent

`sillo.NewAgent` 是一张可以直接用的 Agent 图，也是一份用 Sillo 的节点和运行时机制搭出来的示例。可以直接用，也可以拿它当起点。模型通过 `AgentConfig.LLM` 提供。Sillo 带 OpenAI 和 Anthropic 适配器。其他模型实现 `ai/spec`。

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

![Sillo 内置 Agent 图](example/graphs/new_agent.svg)

这张示例图做这些事：

- 模型和工具调用循环执行，直到模型不再调用工具。
- 可以读写和编辑文件、执行命令、抓取网页、用 Tavily 搜索、加载 skill，以及向用户提问。也可以传入自定义函数工具。文件工具使用这次运行的工作目录和 `SkillRoots`。
- `AsyncTools` 里的工具和 `spawnAgent` 在各自的 frame 里异步执行。主 Agent 继续运行，结果或子 Agent 的消息通过 mail 送回。
- Prompt 会列出仍在运行的父 Agent、兄弟 Agent 和子 Agent。`sendAgent` 向另一个 Agent 投递消息，也可以要求对方回复。
- 配合 `Storer`、稳定的 `GraphId` 和 `ThreadId`，后一次 Launch 可以续上对话。同一 thread 的 Launch 要由调用方串行执行。

## 深入阅读

- [Graph runtime 执行语义](graph/runtime.cn.md)
- [更多图示和 SVG](example/graphs/)
