package base

import (
	"slices"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestBoolRouter(t *testing.T) {
	router := BoolRouter{Branches: map[string][]graph.Route{
		"true": {{Target: "yes"}}, "false": {{Target: "no"}},
	}}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(true)}); len(next) != 1 || next[0].Target != "yes" {
		t.Fatalf("unexpected true branch: %#v", next)
	}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(false)}); len(next) != 1 || next[0].Target != "no" {
		t.Fatalf("unexpected false branch: %#v", next)
	}
}

func TestNullRouter(t *testing.T) {
	router := NullRouter{Branches: map[string][]graph.Route{
		"null": {{Target: "null"}}, "nonNull": {{Target: "non-null"}},
	}}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(nil)}); len(next) != 1 || next[0].Target != "null" {
		t.Fatalf("unexpected null branch: %#v", next)
	}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue("x")}); len(next) != 1 || next[0].Target != "non-null" {
		t.Fatalf("unexpected non-null branch: %#v", next)
	}
}

func TestEmptyRouter(t *testing.T) {
	router := EmptyRouter{Branches: map[string][]graph.Route{
		"empty": {{Target: "empty"}}, "nonEmpty": {{Target: "non-empty"}},
	}}
	for name, value := range map[string]any{
		"string": "", "array": []string{}, "object": map[string]int{},
	} {
		t.Run(name, func(t *testing.T) {
			if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(value)}); len(next) != 1 || next[0].Target != "empty" {
				t.Fatalf("unexpected empty branch: %#v", next)
			}
		})
	}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue("x")}); len(next) != 1 || next[0].Target != "non-empty" {
		t.Fatalf("unexpected non-empty branch: %#v", next)
	}
}

func TestSwitchRouter(t *testing.T) {
	stringRouter := SwitchRouter[string]{Branches: map[string][]graph.Route{
		"a": {{Target: "A"}}, "b": {{Target: "B"}}, "_": {{Target: "default"}},
	}}
	if next := routeInput(t, stringRouter, map[string]*objects.Value{"value": objects.NewValue("b")}); len(next) != 1 || next[0].Target != "B" {
		t.Fatalf("unexpected string branch: %#v", next)
	}
	if next := routeInput(t, stringRouter, map[string]*objects.Value{"value": objects.NewValue("x")}); len(next) != 1 || next[0].Target != "default" {
		t.Fatalf("unexpected string fallback: %#v", next)
	}

	numberRouter := SwitchRouter[float64]{Branches: map[string][]graph.Route{
		"1": {{Target: "A"}}, "2": {{Target: "B"}}, "_": {{Target: "default"}},
	}}
	if next := routeInput(t, numberRouter, map[string]*objects.Value{"value": objects.NewValue(2)}); len(next) != 1 || next[0].Target != "B" {
		t.Fatalf("unexpected number branch: %#v", next)
	}
	if next := routeInput(t, numberRouter, map[string]*objects.Value{"value": objects.NewValue(3)}); len(next) != 1 || next[0].Target != "default" {
		t.Fatalf("unexpected number fallback: %#v", next)
	}
	largeRouter := SwitchRouter[float64]{Branches: map[string][]graph.Route{
		"1000000": {{Target: "A"}}, "_": {{Target: "default"}},
	}}
	if next := routeInput(t, largeRouter, map[string]*objects.Value{"value": objects.NewValue(float64(1000000))}); len(next) != 1 || next[0].Target != "A" {
		t.Fatalf("large number branch: %#v", next)
	}
}

func TestSwitchRouterValueConfig(t *testing.T) {
	branches := map[string][]graph.Route{
		"":  {{Target: "empty"}},
		"a": {{Target: "A"}},
		"0": {{Target: "zero"}},
		"2": {{Target: "two"}},
		"_": {{Target: "default"}},
	}
	if next := routeInput(t, SwitchRouter[string]{Branches: branches, Value: "a"}, nil); len(next) != 1 || next[0].Target != "A" {
		t.Fatalf("string config: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[string]{Branches: branches, Value: ""}, nil); len(next) != 1 || next[0].Target != "empty" {
		t.Fatalf("empty string config: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[string]{Branches: branches}, nil); len(next) != 1 || next[0].Target != "default" {
		t.Fatalf("nil string config: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[string]{Branches: branches, Value: "a"}, map[string]*objects.Value{"value": nil}); len(next) != 1 || next[0].Target != "A" {
		t.Fatalf("explicit nil value: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[float64]{Branches: branches, Value: float64(0)}, nil); len(next) != 1 || next[0].Target != "zero" {
		t.Fatalf("zero config: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[float64]{Branches: branches, Value: float64(2)}, nil); len(next) != 1 || next[0].Target != "two" {
		t.Fatalf("number config: %#v", next)
	}
}

func TestRoutersRejectInvalidInput(t *testing.T) {
	requireRouterError(t, BoolRouter{}, map[string]*objects.Value{"value": objects.NewValue("true")})
	requireRouterError(t, EmptyRouter{}, map[string]*objects.Value{"value": objects.NewValue(false)})
	requireRouterError(t, SwitchRouter[string]{}, map[string]*objects.Value{"value": objects.NewValue(1)})
	requireRouterError(t, RoutesRouter{}, map[string]*objects.Value{"routes": objects.NewValue("routes")})
	requireRouterError(t, MapRoutesRouter{}, map[string]*objects.Value{"routes": objects.NewValue("routes")})
}

func TestRoutersTreatMissingInputAsEmpty(t *testing.T) {
	if next := routeInput(t, BoolRouter{Branches: map[string][]graph.Route{
		"true": {{Target: "true"}}, "false": {{Target: "false"}},
	}}, nil); len(next) != 1 || next[0].Target != "false" {
		t.Fatalf("missing bool input should route false: %#v", next)
	}
	if next := routeInput(t, NullRouter{Branches: map[string][]graph.Route{
		"null": {{Target: "null"}}, "nonNull": {{Target: "non-null"}},
	}}, nil); len(next) != 1 || next[0].Target != "null" {
		t.Fatalf("missing null input should route null: %#v", next)
	}
	if next := routeInput(t, EmptyRouter{Branches: map[string][]graph.Route{
		"empty": {{Target: "empty"}}, "nonEmpty": {{Target: "non-empty"}},
	}}, nil); len(next) != 1 || next[0].Target != "empty" {
		t.Fatalf("missing empty input should route empty: %#v", next)
	}
	if next := routeInput(t, SwitchRouter[string]{Branches: map[string][]graph.Route{
		"known": {{Target: "known"}}, "_": {{Target: "default"}},
	}}, nil); len(next) != 1 || next[0].Target != "default" {
		t.Fatalf("missing switch input should route default: %#v", next)
	}
	if next := routeInput(t, RoutesRouter{}, nil); len(next) != 0 {
		t.Fatalf("missing routes input should return no routes: %#v", next)
	}
	if next := routeInput(t, MapRoutesRouter{Branches: map[string][]graph.Route{
		"_": {{Target: "default"}},
	}}, nil); len(next) != 1 || next[0].Target != "default" {
		t.Fatalf("missing map routes input should route default: %#v", next)
	}
}

func TestPassRouter(t *testing.T) {
	payload := map[string]*objects.Value{"value": objects.NewValue("original")}
	router := PassRouter{Branches: map[string][]graph.Route{
		"a": {{Target: "a"}},
		"b": {{Target: "b", Payload: payload, As: "done", Await: []string{"ready"}}},
	}}

	next := routeInput(t, router, nil)
	if len(next) != 2 || next[0].Target != "a" || next[1].Target != "b" || next[1].As != "done" || !slices.Equal(next[1].Await, []string{"ready"}) || objects.ValueTo[string](next[1].Payload["value"]) != "original" {
		t.Fatalf("unexpected pass routes: %#v", next)
	}
	next[1].Target = "mutated"
	next[1].Payload["value"] = objects.NewValue("mutated")
	next[1].Await[0] = "mutated"

	again := routeInput(t, router, nil)
	if again[1].Target != "b" || objects.ValueTo[string](again[1].Payload["value"]) != "original" || !slices.Equal(again[1].Await, []string{"ready"}) {
		t.Fatalf("returned route mutation leaked: %#v", again[1])
	}
}

func TestRoutesRouter(t *testing.T) {
	router := RoutesRouter{}
	next := routeInput(t, router, map[string]*objects.Value{
		"routes": objects.NewValue([]graph.Route{{Target: "next"}}),
	})
	if len(next) != 1 || next[0].Target != "next" {
		t.Fatalf("unexpected route values: %#v", next)
	}

	next = routeInput(t, router, map[string]*objects.Value{
		"routes": objects.NewValue([]map[string]any{{
			"target":  "jsonNext",
			"payload": map[string]any{"value": "json"},
			"as":      "done",
			"await":   []string{"ready"},
		}}),
	})
	if len(next) != 1 || next[0].Target != "jsonNext" || next[0].As != "done" || !slices.Equal(next[0].Await, []string{"ready"}) || objects.ValueTo[string](next[0].Payload["value"]) != "json" {
		t.Fatalf("unexpected json routes: %#v", next)
	}
}

func TestRoutersAllowEmptyBranches(t *testing.T) {
	if next := routeInput(t, BoolRouter{Branches: map[string][]graph.Route{
		"true": {}, "false": {{Target: "fallback"}},
	}}, map[string]*objects.Value{"value": objects.NewValue(true)}); len(next) != 0 {
		t.Fatalf("bool empty branch returned routes: %#v", next)
	}
	if next := routeInput(t, NullRouter{Branches: map[string][]graph.Route{
		"null": {}, "nonNull": {{Target: "fallback"}},
	}}, map[string]*objects.Value{"value": objects.NewValue(nil)}); len(next) != 0 {
		t.Fatalf("null empty branch returned routes: %#v", next)
	}
	if next := routeInput(t, EmptyRouter{Branches: map[string][]graph.Route{
		"empty": {}, "nonEmpty": {{Target: "fallback"}},
	}}, map[string]*objects.Value{"value": objects.NewValue("")}); len(next) != 0 {
		t.Fatalf("empty router branch returned routes: %#v", next)
	}

	router := SwitchRouter[string]{Branches: map[string][]graph.Route{
		"stop": {}, "_": {{Target: "fallback"}},
	}}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue("stop")}); len(next) != 0 {
		t.Fatalf("switch present empty branch fell back: %#v", next)
	}
	if next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue("unknown")}); len(next) != 1 || next[0].Target != "fallback" {
		t.Fatalf("switch missing branch did not fall back: %#v", next)
	}
}

func TestMapRoutesRouter(t *testing.T) {
	router := MapRoutesRouter{Branches: map[string][]graph.Route{
		"email": {
			{Target: "sendEmail", As: "sent", Await: []string{"ready"}, Payload: map[string]*objects.Value{"priority": objects.NewValue("normal")}},
			{Target: "auditEmail", Payload: map[string]*objects.Value{"kind": objects.NewValue("static")}},
		},
		"sms": {},
		"_":   {{Target: "fallback"}},
	}}

	next := routeInput(t, router, map[string]*objects.Value{"routes": objects.NewValue(map[string][]map[string]any{
		"unknown": {{"ignored": true}},
		"email": {
			{"to": "a@example.com", "target": "changed", "as": "sent-a", "await": []string{"ready-a"}},
			{"payload": map[string]any{"kind": "dynamic", "to": "b@example.com"}, "as": "sent-b", "await": []string{"ready-b"}},
		},
	})})
	if len(next) != 4 {
		t.Fatalf("unexpected route count: %#v", next)
	}
	if next[0].Target != "sendEmail" || next[0].As != "sent-a" || !slices.Equal(next[0].Await, []string{"ready-a"}) {
		t.Fatalf("unexpected first dynamic route: %#v", next[0])
	}
	if objects.ValueTo[string](next[0].Payload["priority"]) != "normal" || objects.ValueTo[string](next[0].Payload["to"]) != "a@example.com" || next[0].Payload["target"] != nil {
		t.Fatalf("unexpected first dynamic payload: %#v", next[0].Payload)
	}
	if next[1].Target != "auditEmail" || next[1].As != "sent-a" || objects.ValueTo[string](next[1].Payload["kind"]) != "static" || objects.ValueTo[string](next[1].Payload["to"]) != "a@example.com" {
		t.Fatalf("unexpected first audit route: %#v", next[1])
	}
	if next[2].Target != "sendEmail" || next[2].As != "sent-b" || !slices.Equal(next[2].Await, []string{"ready-b"}) || objects.ValueTo[string](next[2].Payload["to"]) != "b@example.com" {
		t.Fatalf("unexpected second dynamic route: %#v", next[2])
	}
	if next[3].Target != "auditEmail" || objects.ValueTo[string](next[3].Payload["kind"]) != "dynamic" || objects.ValueTo[string](next[3].Payload["to"]) != "b@example.com" {
		t.Fatalf("dynamic payload did not override template payload: %#v", next[3])
	}

	next[0].Target = "mutated"
	next[0].Payload["to"] = objects.NewValue("mutated")
	next[0].Await[0] = "mutated"
	next = routeInput(t, router, map[string]*objects.Value{"routes": objects.NewValue(map[string][]map[string]any{
		"email": {{"to": "a@example.com"}},
	})})
	if next[0].Target != "sendEmail" || next[0].As != "sent" || !slices.Equal(next[0].Await, []string{"ready"}) || objects.ValueTo[string](next[0].Payload["to"]) != "a@example.com" {
		t.Fatalf("returned route mutation leaked: %#v", next[0])
	}
}

func TestMapRoutesRouterFallback(t *testing.T) {
	router := MapRoutesRouter{Branches: map[string][]graph.Route{
		"email": {{Target: "sendEmail"}}, "sms": {}, "_": {{Target: "fallback"}},
	}}
	if next := routeInput(t, router, map[string]*objects.Value{"routes": objects.NewValue(map[string][]map[string]any{
		"unknown": {{"ignored": true}},
	})}); len(next) != 1 || next[0].Target != "fallback" {
		t.Fatalf("unknown branches should fallback: %#v", next)
	}
	for _, routes := range []map[string][]map[string]any{{"sms": {}}, {"email": {}}} {
		if next := routeInput(t, router, map[string]*objects.Value{"routes": objects.NewValue(routes)}); len(next) != 0 {
			t.Fatalf("empty match should not fallback: %#v", next)
		}
	}
}

func TestRouterPreservesPayloadAndClonesRoutes(t *testing.T) {
	router := BoolRouter{Branches: map[string][]graph.Route{
		"true": {
			{Target: "same", Payload: map[string]*objects.Value{"value": objects.NewValue("original")}},
			{Target: "same", Payload: map[string]*objects.Value{}},
		},
		"false": {{Target: "fallback"}},
	}}

	routes := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(true)})
	if len(routes) != 2 || routes[0].Target != "same" || routes[1].Target != "same" {
		t.Fatalf("unexpected routes: %#v", routes)
	}
	if got := objects.ValueTo[string](routes[0].Payload["value"]); got != "original" {
		t.Fatalf("unexpected explicit payload: %q", got)
	}
	if routes[1].Payload == nil || len(routes[1].Payload) != 0 {
		t.Fatalf("empty payload was not preserved: %#v", routes[1].Payload)
	}
	routes[0].Target = "mutated"
	routes[0].Payload["value"] = objects.NewValue("mutated")
	next := routeInput(t, router, map[string]*objects.Value{"value": objects.NewValue(true)})
	if next[0].Target != "same" || objects.ValueTo[string](next[0].Payload["value"]) != "original" {
		t.Fatalf("returned route mutation leaked into router: %#v", next)
	}
}
