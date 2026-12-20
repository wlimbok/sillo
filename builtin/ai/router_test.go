package ai

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func routeInput(t *testing.T, router graph.Router, input map[string]*objects.Value) []graph.Route {
	t.Helper()
	routes, err := router.Select(context.Background(), input)
	if err != nil {
		t.Fatalf("route input: %v", err)
	}
	return routes
}

func TestMessagePartsRouterReadsObjectMessagesThroughInputConversion(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{
		spec.ToolCallMessage: {{Target: "tool"}},
		"_":                  {{Target: "fallback"}},
	}}
	next := routeInput(t, router, map[string]*objects.Value{
		"message": objects.NewValue(map[string]any{"parts": []any{map[string]any{"type": spec.ToolCallMessage}}}),
	})
	if len(next) != 1 || next[0].Target != "tool" {
		t.Fatalf("unexpected map message route: %#v", next)
	}
}

func TestMessagePartsRouterUsesZeroMessage(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{"_": {{Target: "fallback"}}}}
	next := routeInput(t, router, nil)
	if len(next) != 1 || next[0].Target != "fallback" {
		t.Fatalf("omitted message: %#v", next)
	}
	if message := objects.ValueTo[spec.Message](next[0].Payload[messageKey]); message.Id != "" || message.Role != "" || len(message.Parts) != 0 {
		t.Fatalf("omitted message payload: %#v", message)
	}
}

func TestToolValveValidatesMessageBranches(t *testing.T) {
	router := ToolValve{Branches: map[string][]graph.Route{
		"result": {{Target: "result"}},
		"_":      {{Target: "fallback"}},
	}}
	if _, err := router.Select(context.Background(), map[string]*objects.Value{
		"parts": objects.NewValue("invalid"),
	}); err == nil {
		t.Fatal("ToolValve accepted invalid results")
	}
	routes, err := router.Select(context.Background(), map[string]*objects.Value{
		"parts": objects.NewValue([]spec.Part{{Type: spec.TextMessage, ToolCall: spec.ToolCall{Id: "call-1"}}}),
	})
	if err != nil {
		t.Fatalf("route valid results: %v", err)
	}
	if len(routes) != 1 || routes[0].Target != "result" {
		t.Fatalf("unexpected result routes: %#v", routes)
	}
	parts := objects.ValueTo[[]spec.Part](routes[0].Payload[partsKey])
	if len(parts) != 1 || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("unexpected result payload: %#v", parts)
	}
}

func TestToolValveSendsEveryCallToCall(t *testing.T) {
	router := ToolValve{Branches: map[string][]graph.Route{
		"call":    {{Target: "toolEntry"}},
		"collect": {{Target: "collectResults"}},
	}}
	routes := routeInput(t, router, map[string]*objects.Value{
		"parts": objects.NewValue([]spec.Part{
			{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{"query":"a"}`}},
			{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-2", Name: "spawnAgent", Arguments: `{"messages":[]}`}},
		}),
	})
	if len(routes) != 2 || routes[0].Target != "toolEntry" || routes[1].Target != "collectResults" {
		t.Fatalf("unexpected call routes: %#v", routes)
	}
	if routes[0].As != "" {
		t.Fatalf("call route should not bind alias: %#v", routes[0])
	}
	grouped := objects.ValueTo[[]spec.Part](routes[0].Payload[partsKey])
	if len(grouped) != 2 || grouped[0].ToolCall.Name != "search" || grouped[1].ToolCall.Name != "spawnAgent" {
		t.Fatalf("unexpected call payload: %#v", grouped)
	}
	if !reflect.DeepEqual(routes[1].Await, []string{"toolCall:call-1", "toolCall:call-2"}) {
		t.Fatalf("unexpected collect await: %#v", routes[1].Await)
	}
	collected := objects.ValueTo[[]spec.Part](routes[1].Payload[partsKey])
	if len(collected) != 2 || collected[0].ToolCall.Id != "call-1" || collected[1].ToolCall.Id != "call-2" {
		t.Fatalf("unexpected collect parts: %#v", collected)
	}
}

func TestToolValveRejectsToolNameBranch(t *testing.T) {
	router := ToolValve{Branches: map[string][]graph.Route{
		"search": {{Target: "searchEntry"}},
	}}
	_, err := router.Select(context.Background(), map[string]*objects.Value{
		"parts": objects.NewValue([]spec.Part{}),
	})
	if err == nil || !strings.Contains(err.Error(), "search") {
		t.Fatalf("unexpected tool-name branch error: %v", err)
	}
}

func TestMessagePartsRouter(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{
		spec.ToolCallMessage: {{Target: "tool", Payload: map[string]*objects.Value{"kind": objects.NewValue("hit")}}},
		"_":                  {{Target: "fallback", Payload: map[string]*objects.Value{"kind": objects.NewValue("fallback")}}},
	}}
	message := spec.Message{Id: "m", Role: spec.RoleAssistant, Parts: []spec.Part{{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call"}}}}
	next := routeInput(t, router, map[string]*objects.Value{"message": objects.NewValue(message)})
	if len(next) != 1 || next[0].Target != "tool" || objects.ValueTo[string](next[0].Payload["kind"]) != "hit" {
		t.Fatalf("unexpected matching route: %#v", next)
	}
	if got := objects.ValueTo[spec.Message](next[0].Payload[messageKey]); !reflect.DeepEqual(got, message) {
		t.Fatalf("tool branch message = %#v", got)
	}
	empty := spec.Message{Id: "empty", Role: spec.RoleAssistant}
	if next := routeInput(t, router, map[string]*objects.Value{
		"message": objects.NewValue(empty),
	}); len(next) != 1 || next[0].Target != "fallback" || objects.ValueTo[string](next[0].Payload["kind"]) != "fallback" {
		t.Fatalf("unexpected fallback route: %#v", next)
	} else if got := objects.ValueTo[spec.Message](next[0].Payload[messageKey]); !reflect.DeepEqual(got, empty) {
		t.Fatalf("fallback message = %#v", got)
	}
}

func TestMessagePartsRouterSplitsSameTypeParts(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{
		spec.ToolCallMessage: {{Target: "tool"}},
		spec.TextMessage:     {{Target: "text"}},
		"_":                  {{Target: "fallback"}},
	}}
	for _, parts := range [][]spec.Part{
		{{Type: spec.TextMessage, Content: "hello"}, {Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "a"}}, {Type: spec.TextMessage, Content: "world"}, {Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "b"}}},
		{{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "a"}}, {Type: spec.TextMessage, Content: "hello"}, {Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "b"}}, {Type: spec.TextMessage, Content: "world"}},
	} {
		next := routeInput(t, router, map[string]*objects.Value{
			"message": objects.NewValue(spec.Message{Id: "m", Role: spec.RoleAssistant, Parts: parts}),
		})
		if len(next) != 2 {
			t.Fatalf("unexpected routes: %#v parts=%#v", next, parts)
		}
		byTarget := map[string]spec.Message{}
		for _, route := range next {
			if route.Target == "fallback" {
				t.Fatalf("fallback fired with a matched part type: %#v", next)
			}
			byTarget[route.Target] = objects.ValueTo[spec.Message](route.Payload[messageKey])
		}
		text := byTarget["text"]
		tool := byTarget["tool"]
		if text.Id != "m" || text.Role != spec.RoleAssistant || len(text.Parts) != 2 || text.Parts[0].Content != "hello" || text.Parts[1].Content != "world" {
			t.Fatalf("text message = %#v", text)
		}
		if tool.Id != "m" || len(tool.Parts) != 2 || tool.Parts[0].ToolCall.Id != "a" || tool.Parts[1].ToolCall.Id != "b" {
			t.Fatalf("tool message = %#v", tool)
		}
	}
}

func TestMessagePartsRouterDoesNotFallbackWhileAnotherBranchMatches(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{
		spec.ToolCallMessage: {{Target: "tool"}},
		"_":                  {{Target: "fallback"}},
	}}
	next := routeInput(t, router, map[string]*objects.Value{
		"message": objects.NewValue(spec.Message{Id: "m", Role: spec.RoleAssistant, Parts: []spec.Part{
			{Type: spec.TextMessage, Content: "hello"},
			{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call"}},
		}}),
	})
	if len(next) != 1 || next[0].Target != "tool" {
		t.Fatalf("text leaked onto _: %#v", next)
	}
	got := objects.ValueTo[spec.Message](next[0].Payload[messageKey])
	if got.Id != "m" || len(got.Parts) != 1 || got.Parts[0].Type != spec.ToolCallMessage || got.Parts[0].ToolCall.Id != "call" {
		t.Fatalf("tool branch did not keep only tool parts: %#v", got)
	}
}

func TestMessagePartsRouterAllowsEmptyBranch(t *testing.T) {
	router := MessagePartsRouter{Branches: map[string][]graph.Route{
		spec.ToolCallMessage: {},
		"_":                  {{Target: "fallback"}},
	}}
	if next := routeInput(t, router, map[string]*objects.Value{
		"message": objects.NewValue(spec.Message{Parts: []spec.Part{{Type: spec.ToolCallMessage}, {Type: spec.TextMessage}}}),
	}); len(next) != 0 {
		t.Fatalf("present empty branch fell back: %#v", next)
	}
	if next := routeInput(t, router, map[string]*objects.Value{
		"message": objects.NewValue(spec.Message{Id: "m", Parts: []spec.Part{{Type: spec.TextMessage, Content: "hello"}}}),
	}); len(next) != 1 || next[0].Target != "fallback" {
		t.Fatalf("text did not fall back: %#v", next)
	} else if got := objects.ValueTo[spec.Message](next[0].Payload[messageKey]); got.Id != "m" || len(got.Parts) != 1 || got.Parts[0].Content != "hello" {
		t.Fatalf("fallback message = %#v", got)
	}
}
func TestToolRouterRoutesEachToolCall(t *testing.T) {
	input := []spec.Part{{
		Type:   spec.ToolCallMessage,
		Status: spec.StatusCompleted,
		ToolCall: spec.ToolCall{
			Id:        "call-1",
			Type:      "function",
			Name:      "search",
			Arguments: `{"query":"limbo"}`,
		},
	}, {
		Type:   spec.ToolCallMessage,
		Status: spec.StatusCompleted,
		ToolCall: spec.ToolCall{
			Id:        "call-2",
			Type:      "function",
			Name:      "search",
			Arguments: `{"query":"workflow"}`,
		},
	}}
	routes := routeInput(t, ToolRouter{Branches: map[string][]graph.Route{"_": {{Target: "searchDock"}}}}, map[string]*objects.Value{partsKey: objects.NewValue(input)})
	if len(routes) != 2 || routes[0].Target != "searchDock" || routes[1].Target != "searchDock" {
		t.Fatalf("unexpected routes: %#v", routes)
	}
	if routes[0].As != "toolCall:call-1" || routes[1].As != "toolCall:call-2" {
		t.Fatalf("unexpected route aliases: %#v", routes)
	}
	first := objects.ValueTo[spec.ToolCall](routes[0].Payload["toolCall"])
	if !reflect.DeepEqual(first, input[0].ToolCall) {
		t.Fatalf("unexpected first tool call: %#v", first)
	}
	if got := objects.ValueTo[string](routes[0].Payload["arguments"]); got != input[0].ToolCall.Arguments {
		t.Fatalf("unexpected raw arguments: %q", got)
	}
	if got := objects.ValueTo[string](routes[0].Payload["query"]); got != "limbo" {
		t.Fatalf("unexpected parsed query: %q", got)
	}
	if _, exists := routes[0].Payload[partsKey]; exists {
		t.Fatalf("unexpected parts payload: %#v", routes[0].Payload)
	}
	if got := objects.ValueTo[string](routes[1].Payload["query"]); got != "workflow" {
		t.Fatalf("unexpected second parsed query: %q", got)
	}
}

func TestToolRouterRequiresToolCallMessages(t *testing.T) {
	_, err := (ToolRouter{Branches: map[string][]graph.Route{"_": {{Target: "tool"}}}}).Select(context.Background(), map[string]*objects.Value{
		partsKey: objects.NewValue([]spec.Part{{Type: spec.TextMessage}}),
	})
	if err == nil || !strings.Contains(err.Error(), "must be a tool call") {
		t.Fatalf("unexpected non-tool error: %v", err)
	}
}

func TestToolRouterRequiresObjectArguments(t *testing.T) {
	for _, arguments := range []string{"not-json", `[]`, `null`} {
		t.Run(arguments, func(t *testing.T) {
			_, err := (ToolRouter{Branches: map[string][]graph.Route{"_": {{Target: "tool"}}}}).Select(context.Background(), map[string]*objects.Value{
				partsKey: objects.NewValue([]spec.Part{{
					Type:     spec.ToolCallMessage,
					ToolCall: spec.ToolCall{Id: "call-1", Arguments: arguments},
				}}),
			})
			if err == nil || !strings.Contains(err.Error(), "arguments") {
				t.Fatalf("unexpected arguments error: %v", err)
			}
		})
	}
}

func TestToolRouterRejectsReservedArgumentFields(t *testing.T) {
	for _, arguments := range []string{`{"toolCall":{}}`, `{"arguments":"nested"}`} {
		t.Run(arguments, func(t *testing.T) {
			_, err := (ToolRouter{Branches: map[string][]graph.Route{"_": {{Target: "tool"}}}}).Select(context.Background(), map[string]*objects.Value{
				partsKey: objects.NewValue([]spec.Part{{
					Type:     spec.ToolCallMessage,
					ToolCall: spec.ToolCall{Id: "call-1", Arguments: arguments},
				}}),
			})
			if err == nil || !strings.Contains(err.Error(), "reserved field") {
				t.Fatalf("unexpected reserved-field error: %v", err)
			}
		})
	}
}

func TestToolRouterRoutesByToolName(t *testing.T) {
	router := ToolRouter{Branches: map[string][]graph.Route{
		"spawnAgent": {{Target: "loop"}},
		"_":          {{Target: "tool"}},
	}}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "spawnAgent", Arguments: `{"messages":[]}`}},
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-2", Name: "search", Arguments: `{"query":"limbo"}`}},
	})})
	if len(routes) != 2 || routes[0].Target != "loop" || routes[1].Target != "tool" {
		t.Fatalf("unexpected routes: %#v", routes)
	}
	if routes[0].As != "toolCall:call-1" || routes[1].As != "toolCall:call-2" {
		t.Fatalf("unexpected aliases: %#v", routes)
	}
	if got := objects.ValueTo[string](routes[1].Payload["query"]); got != "limbo" {
		t.Fatalf("unexpected search query: %q", got)
	}
}

func TestToolRouterEmptyNamedBranchDoesNotFallThrough(t *testing.T) {
	router := ToolRouter{Branches: map[string][]graph.Route{
		"search": {},
		"_":      {{Target: "tool"}},
	}}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{}`}},
	})})
	if len(routes) != 0 {
		t.Fatalf("empty branch fell through: %#v", routes)
	}
}

func TestToolRouterRequiresBranch(t *testing.T) {
	_, err := (ToolRouter{Branches: map[string][]graph.Route{
		"spawnAgent": {{Target: "loop"}},
	}}).Select(context.Background(), map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{}`}},
	})})
	if err == nil || !strings.Contains(err.Error(), "no branch") {
		t.Fatalf("unexpected missing-branch error: %v", err)
	}
}

func TestToolRouterRoutesAsyncBatch(t *testing.T) {
	router := ToolRouter{
		Async: []string{"search"},
		Branches: map[string][]graph.Route{
			"search":   {{Target: "searchDock"}},
			"receipt":  {{Target: "receiptDock", Await: []string{"old"}}},
			"register": {{Target: "registerNode", As: "keep-register", Await: []string{"old"}}},
			"complete": {{Target: "completeNode", As: "keep-complete", Await: []string{"old"}}},
			"_":        {{Target: "tool"}},
		},
	}
	call := func(id, name, arguments string) spec.Part {
		return spec.Part{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: id, Name: name, Arguments: arguments}}
	}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		call("call-1", "search", `{"query":"limbo"}`),
		call("call-2", "lookup", `{}`),
		call("call-3", "search", `{}`),
	})})
	if len(routes) != 8 {
		t.Fatalf("unexpected routes: %#v", routes)
	}
	if routes[0].Target != "searchDock" || routes[0].As != "task:call-1" {
		t.Fatalf("unexpected tool route: %#v", routes[0])
	}
	if got := objects.ValueTo[string](routes[0].Payload["query"]); got != "limbo" {
		t.Fatalf("unexpected query: %q", got)
	}
	if _, exists := routes[0].Payload[partsKey]; exists {
		t.Fatalf("tool route carried parts: %#v", routes[0].Payload)
	}
	if routes[1].Target != "receiptDock" || routes[1].As != "toolCall:call-1" || len(routes[1].Await) != 0 {
		t.Fatalf("unexpected receipt: %#v", routes[1])
	}
	parts := objects.ValueTo[[]spec.Part](routes[1].Payload[partsKey])
	if len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != "task started: task:call-1" || parts[0].ToolCall.Id != "call-1" {
		t.Fatalf("unexpected receipt parts: %#v", parts)
	}
	if _, exists := routes[1].Payload["query"]; exists {
		t.Fatalf("receipt carried tool fields: %#v", routes[1].Payload)
	}
	batch := "5cd4e0303f033a281df5df46a311fb5014f169bfebe2ce12bb96fb032eb34b36"
	if routes[2].Target != "completeNode" || routes[2].As != "keep-complete" || !reflect.DeepEqual(routes[2].Await, []string{"task:call-1", batch}) {
		t.Fatalf("unexpected first complete: %#v", routes[2])
	}
	if got := objects.ValueTo[string](routes[2].Payload["name"]); got != "task:call-1" {
		t.Fatalf("unexpected first complete name: %#v", got)
	}
	if got := objects.ValueTo[spec.ToolCall](routes[2].Payload["toolCall"]); got.Id != "call-1" {
		t.Fatalf("unexpected first complete tool call: %#v", got)
	}
	if routes[3].Target != "tool" || routes[3].As != "toolCall:call-2" {
		t.Fatalf("unexpected sync route: %#v", routes[3])
	}
	if routes[4].Target != "searchDock" || routes[4].As != "task:call-3" || routes[5].Target != "receiptDock" || routes[5].As != "toolCall:call-3" {
		t.Fatalf("unexpected second async routes: %#v %#v", routes[4], routes[5])
	}
	if routes[6].Target != "completeNode" || routes[6].As != "keep-complete" || !reflect.DeepEqual(routes[6].Await, []string{"task:call-3", batch}) {
		t.Fatalf("unexpected second complete: %#v", routes[6])
	}
	if got := objects.ValueTo[string](routes[6].Payload["name"]); got != "task:call-3" {
		t.Fatalf("unexpected second complete name: %#v", got)
	}
	if got := objects.ValueTo[spec.ToolCall](routes[6].Payload["toolCall"]); got.Id != "call-3" {
		t.Fatalf("unexpected second complete tool call: %#v", got)
	}
	names := []string{"task:call-1", "task:call-3"}
	if routes[7].Target != "registerNode" || routes[7].As != batch || len(routes[7].Await) != 0 {
		t.Fatalf("unexpected register route: %#v", routes[7])
	}
	if got := objects.ValueTo[[]string](routes[7].Payload["names"]); !reflect.DeepEqual(got, names) {
		t.Fatalf("unexpected register names: %#v", got)
	}
}

func TestToolRouterSkipsBatchRoutesWithoutAsyncCall(t *testing.T) {
	router := ToolRouter{
		Async: []string{"search"},
		Branches: map[string][]graph.Route{
			"search":   {{Target: "searchDock"}},
			"receipt":  {{Target: "receiptDock"}},
			"register": {{Target: "registerNode"}},
			"complete": {{Target: "completeNode"}},
			"_":        {{Target: "tool"}},
		},
	}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}},
	})})
	if len(routes) != 1 || routes[0].Target != "tool" || routes[0].As != "toolCall:call-1" {
		t.Fatalf("unexpected sync-only routes: %#v", routes)
	}
}

func TestToolRouterRequiresAsyncTargets(t *testing.T) {
	branches := map[string][]graph.Route{
		"receipt":  {{Target: "receiptDock"}},
		"register": {{Target: "registerNode"}},
		"complete": {{Target: "completeNode"}},
		"_":        {{Target: "tool"}},
	}
	input := map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}},
	})}
	for _, missing := range []string{"receipt", "register", "complete"} {
		t.Run(missing, func(t *testing.T) {
			got := map[string][]graph.Route{}
			for name, routes := range branches {
				if name != missing {
					got[name] = routes
				}
			}
			_, err := (ToolRouter{Async: []string{"search"}, Branches: got}).Select(context.Background(), input)
			if err == nil || !strings.Contains(err.Error(), missing+" route") {
				t.Fatalf("unexpected missing-target error: %v", err)
			}
		})
	}
	branches["receipt"] = nil
	_, err := (ToolRouter{Async: []string{"search"}, Branches: branches}).Select(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), "receipt route") {
		t.Fatalf("empty receipt route was accepted: %v", err)
	}
}

func TestToolRouterRejectsBlankAndReservedAsyncNames(t *testing.T) {
	router := ToolRouter{Branches: map[string][]graph.Route{
		"receipt":  {{Target: "receiptDock"}},
		"register": {{Target: "registerNode"}},
		"complete": {{Target: "completeNode"}},
		"_":        {{Target: "tool"}},
	}}
	input := map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "lookup", Arguments: `{}`}},
	})}
	for _, name := range []string{" ", "receipt", "register", "complete", "_"} {
		t.Run(name, func(t *testing.T) {
			router.Async = []string{name}
			_, err := router.Select(context.Background(), input)
			if err == nil {
				t.Fatal("invalid async name was accepted")
			}
		})
	}
}

func TestToolRouterEmptyAsyncBranchEmitsNothing(t *testing.T) {
	router := ToolRouter{
		Async: []string{"search"},
		Branches: map[string][]graph.Route{
			"search":   {},
			"receipt":  {{Target: "receiptDock"}},
			"register": {{Target: "registerNode"}},
			"complete": {{Target: "completeNode"}},
			"_":        {{Target: "tool"}},
		},
	}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{}`}},
	})})
	if len(routes) != 0 {
		t.Fatalf("empty async branch emitted routes: %#v", routes)
	}
}

func TestToolRouterAsyncFallbackUsesTaskAlias(t *testing.T) {
	router := ToolRouter{
		Async: []string{"search"},
		Branches: map[string][]graph.Route{
			"receipt":  {{Target: "receiptDock"}},
			"register": {{Target: "registerNode"}},
			"complete": {{Target: "completeNode"}},
			"_":        {{Target: "tool"}},
		},
	}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{}`}},
	})})
	if len(routes) != 4 || routes[0].Target != "tool" || routes[0].As != "task:call-1" || routes[1].As != "toolCall:call-1" {
		t.Fatalf("unexpected fallback routes: %#v", routes)
	}
	batch := "62c04527ffb08d096ed69ecee25d6195d36046ac8f44872dda6a41353dd3e29e"
	if routes[2].Target != "completeNode" || !reflect.DeepEqual(routes[2].Await, []string{"task:call-1", batch}) || objects.ValueTo[string](routes[2].Payload["name"]) != "task:call-1" || objects.ValueTo[spec.ToolCall](routes[2].Payload["toolCall"]).Id != "call-1" {
		t.Fatalf("unexpected complete route: %#v", routes[2])
	}
	if routes[3].Target != "registerNode" || routes[3].As != batch || len(routes[3].Await) != 0 {
		t.Fatalf("unexpected register route: %#v", routes[3])
	}
}

func TestToolRouterInputOverridesAsync(t *testing.T) {
	router := ToolRouter{
		Async: []string{"search"},
		Branches: map[string][]graph.Route{
			"search": {{Target: "searchDock"}},
			"_":      {{Target: "tool"}},
		},
	}
	routes := routeInput(t, router, map[string]*objects.Value{
		partsKey: objects.NewValue([]spec.Part{
			{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "search", Arguments: `{}`}},
		}),
		"async": objects.NewValue([]string{}),
	})
	if len(routes) != 1 || routes[0].Target != "searchDock" || routes[0].As != "toolCall:call-1" {
		t.Fatalf("input did not clear async: %#v", routes)
	}
}

func TestToolRouterReservedBranchIsNotAToolName(t *testing.T) {
	router := ToolRouter{Branches: map[string][]graph.Route{
		"receipt": {{Target: "receiptDock"}},
		"_":       {{Target: "tool"}},
	}}
	routes := routeInput(t, router, map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{
		{Type: spec.ToolCallMessage, ToolCall: spec.ToolCall{Id: "call-1", Name: "receipt", Arguments: `{}`}},
	})})
	if len(routes) != 1 || routes[0].Target != "tool" || routes[0].As != "toolCall:call-1" {
		t.Fatalf("reserved branch was used as a tool: %#v", routes)
	}
}
