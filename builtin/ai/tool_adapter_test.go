package ai

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestToolResultsCollectorWrapsPromiseResults(t *testing.T) {
	input := []spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search"}},
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-2", Name: "search"}},
	}
	g, err := (&graph.Builder{}).
		AddFuncRouter("route", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: "worker1", As: "toolCall:call-1"},
				{Target: "worker2", As: "toolCall:call-2"},
				{Target: "collect", Await: []string{"toolCall:call-1", "toolCall:call-2"}, Payload: map[string]*objects.Value{partsKey: objects.NewValue(input)}},
			}, nil
		}, &graph.NodeOptions{Next: []string{"worker1", "worker2", "collect"}}).
		AddFuncActor("worker1", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{{Type: spec.TextMessage, Content: "first"}})}, nil
		}, nil).
		AddFuncActor("worker2", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{{Type: spec.TextMessage, Content: "second"}})}, nil
		}, nil).
		AddActor("collect", ToolResultsCollector{}, nil).
		SetEntry("route", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build collector graph: %v", err)
	}
	var output map[string]*objects.Value
	var status string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run collector graph: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("collector graph status: %s", status)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 2 || parts[0].Content != "first" || parts[1].Content != "second" {
		t.Fatalf("unexpected collected parts: %#v", parts)
	}
	if parts[0].ToolCall.Id != "call-1" || parts[1].ToolCall.Id != "call-2" {
		t.Fatalf("unexpected collected metadata: %#v", parts)
	}
}

func TestToolResultsCollectorKeepsPromiseParts(t *testing.T) {
	call := spec.ToolCall{Id: "call-1", Name: "search"}
	input := []spec.Part{{Type: spec.ToolCallMessage, ToolCall: call}}
	result := []spec.Part{
		{Type: spec.TextMessage, Content: "one", ToolCall: call},
		{Type: spec.TextMessage, Content: "two", ToolCall: call},
	}
	g, err := (&graph.Builder{}).
		AddFuncRouter("route", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: "worker", As: "toolCall:call-1"},
				{Target: "collect", Await: []string{"toolCall:call-1"}, Payload: map[string]*objects.Value{partsKey: objects.NewValue(input)}},
			}, nil
		}, &graph.NodeOptions{Next: []string{"worker", "collect"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{partsKey: objects.NewValue(result)}, nil
		}, nil).
		AddActor("collect", ToolResultsCollector{}, nil).
		SetEntry("route", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build collector graph: %v", err)
	}
	var output map[string]*objects.Value
	var status string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run collector graph: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("collector graph status: %s", status)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if !reflect.DeepEqual(parts, result) {
		t.Fatalf("unexpected collected parts: %#v", parts)
	}
}

func TestToolResultsCollectorTurnsFailedPromiseIntoToolResult(t *testing.T) {
	input := []spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-ok", Name: "search"}},
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-bad", Name: "search"}},
	}
	g, err := (&graph.Builder{}).
		AddFuncRouter("route", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{
				{Target: "ok", As: "toolCall:call-ok"},
				{Target: "bad", As: "toolCall:call-bad"},
				{Target: "collect", Await: []string{"toolCall:call-ok", "toolCall:call-bad"}, Payload: map[string]*objects.Value{partsKey: objects.NewValue(input)}},
			}, nil
		}, &graph.NodeOptions{Next: []string{"ok", "bad", "collect"}}).
		AddFuncActor("ok", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{{Type: spec.TextMessage, Content: "done"}})}, nil
		}, nil).
		AddFuncActor("bad", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, fmt.Errorf("worker failed")
		}, &graph.NodeOptions{Dock: true}).
		AddActor("collect", ToolResultsCollector{}, nil).
		SetEntry("route", nil).
		SetExit("collect", nil).
		AddAsync("route", []string{"bad"}).
		Build()
	if err != nil {
		t.Fatalf("build collector graph: %v", err)
	}
	var output map[string]*objects.Value
	var status string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run collector graph: %v", err)
	}
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("collector graph status: %s", status)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 2 || parts[0].Content != "done" || parts[0].ToolCall.Id != "call-ok" {
		t.Fatalf("successful promise was not kept: %#v", parts)
	}
	if parts[1].Type != spec.TextMessage || !strings.Contains(parts[1].Content, "worker failed") || parts[1].ToolCall.Id != "call-bad" {
		t.Fatalf("failed promise was not collected as a tool result: %#v", parts)
	}
}

func TestToolResultsCollectorRejectsMissingPromise(t *testing.T) {
	input := []spec.Part{{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-missing", Name: "search"}}}
	g, err := (&graph.Builder{}).
		AddFuncRouter("route", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{{Target: "collect", Payload: map[string]*objects.Value{partsKey: objects.NewValue(input)}}}, nil
		}, &graph.NodeOptions{Next: []string{"collect"}}).
		AddActor("collect", ToolResultsCollector{}, nil).
		SetEntry("route", nil).
		SetExit("collect", nil).
		Build()
	if err != nil {
		t.Fatalf("build collector graph: %v", err)
	}
	var status, message string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.NodeErrEvent {
			for _, value := range event.Data {
				details := objects.ValueTo[map[string]*objects.Value](value)
				message = objects.ValueTo[string](details["message"])
			}
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("run collector graph: %v", err)
	}
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(message, "does not exist") {
		t.Fatalf("missing promise status=%s error=%q", status, message)
	}
}
