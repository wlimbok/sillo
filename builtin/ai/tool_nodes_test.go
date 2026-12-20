package ai

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/storer"
)

func runToolDefinition(t *testing.T, name string, actor graph.Actor) spec.ToolDef {
	t.Helper()
	compiled, err := (&graph.Builder{}).
		AddActor(name, actor, nil).
		SetEntry(name, nil).
		SetExit(name, nil).
		Build()
	if err != nil {
		t.Fatalf("build tool definition graph: %v", err)
	}
	var definition spec.ToolDef
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			definition = objects.ValueTo[spec.ToolDef](output["toolDef"])
		}
	})
	return definition
}

func TestAskUserQuestionsToolDef(t *testing.T) {
	definition := runToolDefinition(t, "ask", AskUserQuestionsToolDef{})
	properties, _ := definition.InputSchema["properties"].(map[string]jsonschema.Value)
	questions, _ := properties["questions"]
	item, _ := questions["items"].(jsonschema.Value)
	itemProps, _ := item["properties"].(map[string]jsonschema.Value)
	question, _ := itemProps["question"]
	if definition.Name != "ask" || definition.InputSchema["type"] != "object" || definition.InputSchema["additionalProperties"] != false || questions["type"] != "array" || item["type"] != "object" || item["additionalProperties"] != false || question["type"] != "string" {
		t.Fatalf("unexpected default AskUserQuestions definition: %#v", definition)
	}
	output, err := (AskUserQuestionsToolDef{Name: "clarify"}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build configured AskUserQuestions definition: %v", err)
	}
	if got := objects.ValueTo[spec.ToolDef](output["toolDef"]).Name; got != "clarify" {
		t.Fatalf("unexpected configured AskUserQuestions name: %q", got)
	}
}

func TestSpawnAgentToolDef(t *testing.T) {
	definition := runToolDefinition(t, "spawn", SpawnAgentToolDef{})
	properties, _ := definition.InputSchema["properties"].(map[string]jsonschema.Value)
	name, _ := properties["name"]
	messages, _ := properties["messages"]
	allowed, _ := properties["allowedTools"]
	message, _ := messages["items"].(jsonschema.Value)
	messageProps, _ := message["properties"].(map[string]jsonschema.Value)
	parts, _ := messageProps["parts"]
	part, _ := parts["items"].(jsonschema.Value)
	partProps, _ := part["properties"].(map[string]jsonschema.Value)
	role, _ := messageProps["role"]
	partType, _ := partProps["type"]
	content, _ := partProps["content"]
	if definition.Name != "spawn" || definition.InputSchema["type"] != "object" || definition.InputSchema["additionalProperties"] != false || name["type"] != "string" || messages["type"] != "array" || messages["minItems"] != int64(1) || allowed["type"] != "array" || !strings.Contains(fmt.Sprint(allowed["description"]), "tools available to you") || message["type"] != "object" || message["additionalProperties"] != false || role["enum"] == nil || parts["type"] != "array" || part["additionalProperties"] != false || partType["enum"] == nil || content["type"] != "string" {
		t.Fatalf("unexpected default SpawnAgent definition: %#v", definition)
	}
	output, err := (SpawnAgentToolDef{Name: "worker"}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build configured SpawnAgent definition: %v", err)
	}
	if got := objects.ValueTo[spec.ToolDef](output["toolDef"]).Name; got != "worker" {
		t.Fatalf("unexpected configured SpawnAgent name: %q", got)
	}
}

func TestAskUserQuestionsSuspends(t *testing.T) {
	const (
		questions = "questions"
		answers   = "answers"
	)
	arguments := `[{"question":"Continue?"}]`
	g := buildAskUserQuestionsGraph(t, map[string]*objects.Value{
		"arguments": objects.NewValue(arguments),
	})
	store := storer.NewMemory()
	var taskId, checkpointId, firstStatus string
	var message map[string]*objects.Value
	if err := g.Launch(graph.Config{Storer: store, ThreadId: "ask-user-questions"}).Range(func(event graph.Event) {
		switch event.Name {
		case graph.SuspendEvent:
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
			for id, value := range event.Data {
				taskId = id
				details := objects.ValueTo[map[string]*objects.Value](value)
				message = objects.ValueTo[map[string]*objects.Value](details["message"])
			}
		case graph.EofEvent:
			firstStatus = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range first run: %v", err)
	}
	hint := objects.ValueTo[map[string]any](message["responseHint"])
	schema, _ := hint["schema"].(map[string]any)
	if firstStatus != graph.RuntimeStatusSuspended || taskId == "" || checkpointId == "" ||
		objects.ValueTo[string](message[questions]) != arguments || hint["key"] != answers || hint["type"] != "json_string" || schema["type"] != "array" {
		t.Fatalf("unexpected suspend: status=%q task=%q checkpoint=%q message=%#v", firstStatus, taskId, checkpointId, message)
	}

	output, status := runAskUserQuestions(t, g, graph.Config{
		Storer:       store,
		ThreadId:     "ask-user-questions",
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {answers: objects.NewValue("yes")},
		},
	})
	result := objects.ValueTo[map[string]any](output["result"])
	parts := objects.ValueTo[[]spec.Part](objects.NewValue(result["parts"]))
	if status != graph.RuntimeStatusCompleted || len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != "yes" {
		t.Fatalf("unexpected resume: status=%q output=%#v", status, output)
	}
}

func TestAskUserQuestionsRequiresStringArguments(t *testing.T) {
	g := buildAskUserQuestionsGraph(t, map[string]*objects.Value{})
	_, status := runAskUserQuestions(t, g, graph.Config{Input: map[string]*objects.Value{}})
	if status != graph.RuntimeStatusNodeFailed {
		t.Fatalf("missing arguments status: %s", status)
	}
}

func TestAskUserQuestionsRejectsNonStringResume(t *testing.T) {
	g := buildAskUserQuestionsGraph(t, map[string]*objects.Value{
		"arguments": objects.NewValue(`[{"question":"Continue?"}]`),
	})
	store := storer.NewMemory()
	var taskId, checkpointId string
	if err := g.Launch(graph.Config{Storer: store, ThreadId: "ask-user-questions-bad-resume"}).Range(func(event graph.Event) {
		if event.Name == graph.SuspendEvent {
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
			for id := range event.Data {
				taskId = id
			}
		}
	}); err != nil {
		t.Fatalf("range first run: %v", err)
	}
	_, status := runAskUserQuestions(t, g, graph.Config{
		Storer:       store,
		ThreadId:     "ask-user-questions-bad-resume",
		CheckpointId: checkpointId,
		ResumeInput: map[string]map[string]*objects.Value{
			taskId: {"answers": objects.NewValue(1)},
		},
	})
	if status != graph.RuntimeStatusNodeFailed {
		t.Fatalf("non-string resume status: %s", status)
	}
}

func buildAskUserQuestionsGraph(t *testing.T, payload map[string]*objects.Value) *graph.Graph {
	t.Helper()
	const (
		componentName = "ask"
		promiseAlias  = "asked"
		trigger       = "trigger"
		promiseName   = "promiseName"
		promiseNode   = "promise"
	)
	g, err := (&graph.Builder{}).
		AddComponent(componentName, NewAskUserQuestionsComponentFactory()).
		AddActor(trigger, base.Pass{}, &graph.NodeOptions{Next: []string{trigger + "Router"}}).
		AddFuncRouter(trigger+"Router", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: componentName, As: promiseAlias, Payload: payload},
				{Target: promiseName, Await: []string{promiseAlias}},
			}, nil
		}, &graph.NodeOptions{Next: []string{componentName, promiseName}}).
		AddActor(promiseName, base.Const{Value: promiseAlias}, &graph.NodeOptions{
			Next: []string{promiseNode},
			Keymaps: map[string]map[string]string{
				promiseNode: {"value": "name"},
			},
		}).
		AddActor(promiseNode, runtime.GetPromise{}, nil).
		SetEntry(trigger, nil).
		SetExit(promiseNode, nil).
		Build("ask-user-questions")
	if err != nil {
		t.Fatalf("build AskUserQuestions graph: %v", err)
	}
	return g
}

func runAskUserQuestions(t *testing.T, g *graph.Graph, config graph.Config) (map[string]*objects.Value, string) {
	t.Helper()
	var output map[string]*objects.Value
	var status string
	if err := g.Launch(config).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run AskUserQuestions graph: %v", err)
	}
	return output, status
}
