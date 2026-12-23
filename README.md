# Sillo

[中文](README.zh-CN.md)

Sillo is a stateful graph runtime for Go applications. It combines ordinary Go logic and AI calls in composable workflows, with concurrent scheduling, retries, suspension, checkpointing, and recovery. The model is supplied by the caller.

## Core capabilities

- **Composable execution graphs**: combine Go code, model calls, tools, and control flow in one graph.
- **Concurrent scheduling**: run concurrent tasks and independent frames, with explicit synchronous waits and asynchronous lifecycles.
- **Suspend, resume, and retry**: pause a run, continue it later, and retry failed tasks according to policy.
- **Checkpoint persistence**: with a `Storer`, save runtime state and resume from a checkpoint after interruption.
- **Subgraph runs**: nested graphs use isolated runtimes and RunIds; retained child runs can be inspected and receive mail by RunId.

## Quick start

Requires Go 1.25 or later. Save this as `main.go` in a new app directory. Run these commands there; skip `go mod init` if the directory is already in a Go module:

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
	userInput := "Explain in one sentence what a graph runtime does."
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

![Quick start graph](example/graphs/quick_start.svg)

The sample prompt is set in `main`. The `prompt` node turns that text into the user message, and `ask` calls the model. Replace `userInput` with the text your application receives.

## Built-in agent

`sillo.NewAgent` is one ready-made agent graph, and a sample of how Sillo's nodes use the runtime. Use it directly, or take it as a starting point. The model is supplied through `AgentConfig.LLM`. Sillo includes OpenAI and Anthropic adapters. Another model implements `ai/spec`.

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

Launch it the same way as the quick start, and pass `messages` in `graph.Config.Input`:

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

The graph is in [workflow.go](workflow.go).

![Sillo built-in agent graph](example/graphs/new_agent.svg)

This sample does the following:

- It loops model and tool calls until the model stops calling tools.
- It can read, write, and edit files, run a shell, fetch a web page, search with Tavily, load a skill, and ask the user a question. Custom function tools can be supplied as well. File tools use the run's working directory and `SkillRoots`.
- Tools named in `AsyncTools`, and `spawnAgent`, run on their own frames. The main agent continues, and mail brings the result or the child agent's message back.
- The prompt names the parent, sibling, and child agents that are still running. `sendAgent` posts a message to another agent and can ask for a reply.
- With a `Storer`, a stable `GraphId`, and a `ThreadId`, a later launch resumes the conversation. Launches that share a thread must be serialized by the caller.

## Further reading

- [Graph runtime semantics](graph/runtime.md)
- [More graph examples and SVGs](example/graphs/)
