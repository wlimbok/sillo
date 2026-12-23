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
	"encoding/json"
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
		printEvent(event)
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

func printEvent(event graph.Event) {
	data, _ := json.Marshal(event.Data)
	meta, _ := json.Marshal(event.Meta)
	fmt.Printf("%s data=%s meta=%s\n", event.Name, data, meta)
}
```

![Quick start graph](example/graphs/quick_start.svg)

The sample prompt is set in `main`. The `prompt` node turns that text into the user message, and `ask` calls the model. Replace `userInput` with the text your application receives. Every event is printed. `__END__` also prints the model text.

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

## Retry and resume

The quick start shows one successful model call. A run also has to survive a failed task and a stop in the middle. This program does not call a model. `work` fails once, and the graph retries it. `pause` then suspends the run, and the `Storer` keeps that checkpoint. The second launch continues from the checkpoint.

Save it as `resume.go` and run `go run resume.go` in the module from the quick start.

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

Both launches print every event. The first launch then prints one retry and a checkpoint id. The second launch prints `resumed`.

## Events

A run is a stream of events. The samples print each one as it happens: the name is what happened, `data` is the payload, and `meta` says where. Task events carry `_task_id`, `_op_id`, `_frame`, and `_executor`, so one line identifies the attempt, the logical operation, and the frame. That is the debug log. There is no separate tracer.

- `__LAUNCH__` begins the run.
- `__START__` opens its visible lifecycle. Resuming the same runtime does not emit it again.
- `__TASKSTART__` starts one task attempt. `__TASKEND__` finishes that attempt.
- `__RETRY__` schedules the failed attempt again, according to the retry policy.
- `__NODEERROR__` is a node failure. `data` contains `executor` and `message`.
- `__ERROR__` is a failed run.
- `__SUSPEND__` means the run stopped in the middle.
- `__IDLE__` means nothing can run until mail arrives.
- `__CANCEL__` means the run was canceled.
- `__STORE__` means a checkpoint was written. `checkpointId` is in `data`.
- `__SHARE__` is a write to shared state. `__RACK__` is a write to the current frame's cargo. Both carry `values` and `updates`.
- `__TAKEMAILS__` means a task took mail. `types` and `ids` list what was taken.
- A name starting with `__CUSTOM__` was emitted by the caller.
- `__END__` means the run finished normally. Suspend, idle, failure, and cancel do not emit it.
- `__EOF__` ends the stream. Its `data` carries the final `status`.

Field details are in [graph/runtime.md](graph/runtime.md).

## Further reading

- [Graph runtime semantics](graph/runtime.md)
- [More graph examples and SVGs](example/graphs/)
