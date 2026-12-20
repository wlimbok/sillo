package base

import (
	"context"
	"reflect"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestArrayNodes(t *testing.T) {
	made := performNode(t, ArrayFrom{}, map[string]*objects.Value{
		"second": objects.NewValue(2), "first": objects.NewValue("a"),
	})
	if got := objects.ValueTo[[]any](made["result"]); !reflect.DeepEqual(got, []any{"a", 2}) {
		t.Fatalf("unexpected array: %#v", got)
	}
	if got := objects.ValueTo[[]string](made["keys"]); !reflect.DeepEqual(got, []string{"first", "second"}) {
		t.Fatalf("unexpected array keys: %#v", got)
	}

	empty := performNode(t, ArrayFrom{}, nil)
	if got := objects.ValueTo[[]any](empty["result"]); len(got) != 0 {
		t.Fatalf("empty input returned values: %#v", got)
	}
	if got := objects.ValueTo[[]string](empty["keys"]); len(got) != 0 {
		t.Fatalf("empty input returned keys: %#v", got)
	}

	item := performNode(t, ArrayGetItem{}, map[string]*objects.Value{"array": made["result"], "index": objects.NewValue(1)})
	if got := objects.ValueTo[int](item["result"]); got != 2 {
		t.Fatalf("unexpected item: %v", got)
	}

	appended := performNode(t, ArrayAppendItem{}, map[string]*objects.Value{"array": made["result"], "value": objects.NewValue(true)})
	concatenated := performNode(t, ArrayConcat{}, map[string]*objects.Value{
		"left": appended["result"], "right": objects.NewValue([]any{"tail"}),
	})
	sliced := performNode(t, ArraySlice{}, map[string]*objects.Value{
		"array": concatenated["result"], "start": objects.NewValue(1), "end": objects.NewValue(3),
	})
	if got := objects.ValueTo[[]any](sliced["result"]); !reflect.DeepEqual(got, []any{2, true}) {
		t.Fatalf("unexpected slice: %#v", got)
	}
	tail := performNode(t, ArraySlice{}, map[string]*objects.Value{
		"array": concatenated["result"], "start": objects.NewValue(2),
	})
	if got := objects.ValueTo[[]any](tail["result"]); !reflect.DeepEqual(got, []any{true, "tail"}) {
		t.Fatalf("unexpected tail slice: %#v", got)
	}
	split := performNode(t, ArraySplit{}, map[string]*objects.Value{
		"array": concatenated["result"], "index": objects.NewValue(2),
	})
	if got := objects.ValueTo[[]any](split["left"]); !reflect.DeepEqual(got, []any{"a", 2}) {
		t.Fatalf("unexpected split left: %#v", got)
	}
	if got := objects.ValueTo[[]any](split["right"]); !reflect.DeepEqual(got, []any{true, "tail"}) {
		t.Fatalf("unexpected split right: %#v", got)
	}
	reversed := performNode(t, ArrayReverse{}, map[string]*objects.Value{
		"array": concatenated["result"],
	})
	if got := objects.ValueTo[[]any](reversed["result"]); !reflect.DeepEqual(got, []any{"tail", true, 2, "a"}) {
		t.Fatalf("unexpected reverse result: %#v", got)
	}
	set := performNode(t, ArraySetItem{}, map[string]*objects.Value{
		"array": made["result"], "index": objects.NewValue(0), "value": objects.NewValue("changed"),
	})
	if got := objects.ValueTo[[]any](set["result"]); !reflect.DeepEqual(got, []any{"changed", 2}) {
		t.Fatalf("unexpected set result: %#v", got)
	}
	deleted := performNode(t, ArrayDeleteItem{}, map[string]*objects.Value{
		"array": set["result"], "index": objects.NewValue(1),
	})
	if got := objects.ValueTo[[]any](deleted["result"]); !reflect.DeepEqual(got, []any{"changed"}) {
		t.Fatalf("unexpected delete result: %#v", got)
	}
	if got := objects.ValueTo[[]any](made["result"]); !reflect.DeepEqual(got, []any{"a", 2}) {
		t.Fatalf("array operation mutated input: %#v", got)
	}
}

func TestArrayNodesReadTypedSlicesAndWriteValueArrays(t *testing.T) {
	type item struct {
		Name string
	}

	input := []item{{Name: "a"}, {Name: "b"}}
	gotItem := performNode(t, ArrayGetItem{}, map[string]*objects.Value{
		"array": objects.NewValue(input), "index": objects.NewValue(1),
	})
	if got := objects.ValueTo[item](gotItem["result"]); got.Name != "b" {
		t.Fatalf("unexpected typed item: %#v", got)
	}

	sliced := performNode(t, ArraySlice{}, map[string]*objects.Value{
		"array": objects.NewValue(input), "start": objects.NewValue(0), "end": objects.NewValue(1),
	})
	if got := objects.ValueTo[any](sliced["result"]); !reflect.DeepEqual(got, []any{item{Name: "a"}}) {
		t.Fatalf("unexpected value slice: %#v", got)
	}

	appended := performNode(t, ArrayAppendItem{}, map[string]*objects.Value{
		"array": objects.NewValue(input), "value": objects.NewValue(item{Name: "c"}),
	})
	concatenated := performNode(t, ArrayConcat{}, map[string]*objects.Value{
		"left": appended["result"], "right": objects.NewValue([]item{{Name: "d"}}),
	})
	if got := objects.ValueTo[any](concatenated["result"]); !reflect.DeepEqual(got, []any{item{Name: "a"}, item{Name: "b"}, item{Name: "c"}, item{Name: "d"}}) {
		t.Fatalf("unexpected value concat: %#v", got)
	}
}

func TestArrayConcatAndAppendUseFieldNameOrder(t *testing.T) {
	concatenated := performNode(t, ArrayConcat{}, map[string]*objects.Value{
		"right": objects.NewValue([]any{"b"}),
		"left":  objects.NewValue([]any{"a"}),
		"mid":   objects.NewValue([]any{"m"}),
	})
	if got := objects.ValueTo[[]any](concatenated["result"]); !reflect.DeepEqual(got, []any{"a", "m", "b"}) {
		t.Fatalf("unexpected field-name concat: %#v", got)
	}
	onlyLeft := performNode(t, ArrayConcat{}, map[string]*objects.Value{
		"left": objects.NewValue([]any{"a"}),
	})
	if got := objects.ValueTo[[]any](onlyLeft["result"]); !reflect.DeepEqual(got, []any{"a"}) {
		t.Fatalf("unexpected single-side concat: %#v", got)
	}
	empty := performNode(t, ArrayConcat{}, nil)
	if got := objects.ValueTo[[]any](empty["result"]); len(got) != 0 {
		t.Fatalf("empty concat returned values: %#v", got)
	}
	wrong := performNode(t, ArrayConcat{}, map[string]*objects.Value{
		"left": objects.NewValue("nope"),
	})
	if got := objects.ValueTo[[]any](wrong["result"]); len(got) != 0 {
		t.Fatalf("non-array concat: %#v", got)
	}

	appended := performNode(t, ArrayAppendItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{1}),
		"value": objects.NewValue("v"),
		"extra": objects.NewValue("e"),
	})
	if got := objects.ValueTo[[]any](appended["result"]); !reflect.DeepEqual(got, []any{1, "e", "v"}) {
		t.Fatalf("unexpected field-name append: %#v", got)
	}
	withNull := performNode(t, ArrayAppendItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{}),
		"value": objects.NewValue(nil),
	})
	if got := objects.ValueTo[[]any](withNull["result"]); len(got) != 1 || got[0] != nil {
		t.Fatalf("unexpected null append: %#v", got)
	}
	baseOnly := performNode(t, ArrayAppendItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{1}),
	})
	if got := objects.ValueTo[[]any](baseOnly["result"]); !reflect.DeepEqual(got, []any{1}) {
		t.Fatalf("unexpected array without items: %#v", got)
	}
}

func TestArrayDifferenceAndIntersection(t *testing.T) {
	array := objects.NewValue([]any{"a", "b", "a", "c"})
	other := objects.NewValue([]any{"a", "d"})
	difference := performNode(t, ArrayDifference{}, map[string]*objects.Value{"array": array, "other": other})
	if got := objects.ValueTo[[]any](difference["result"]); !reflect.DeepEqual(got, []any{"b", "c"}) {
		t.Fatalf("unexpected difference: %#v", got)
	}
	intersection := performNode(t, ArrayIntersection{}, map[string]*objects.Value{"array": array, "other": other})
	if got := objects.ValueTo[[]any](intersection["result"]); !reflect.DeepEqual(got, []any{"a", "a"}) {
		t.Fatalf("unexpected intersection: %#v", got)
	}
	kept := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"array": array, "other": objects.NewValue([]any{}),
	})
	if got := objects.ValueTo[[]any](kept["result"]); !reflect.DeepEqual(got, []any{"a", "b", "a", "c"}) {
		t.Fatalf("empty other changed the array: %#v", got)
	}
	none := performNode(t, ArrayIntersection{}, map[string]*objects.Value{
		"array": array, "other": objects.NewValue([]any{}),
	})
	if got := objects.ValueTo[[]any](none["result"]); len(got) != 0 {
		t.Fatalf("empty other intersection: %#v", got)
	}
	several := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"a": array,
		"b": objects.NewValue([]any{"a"}),
		"c": objects.NewValue([]any{"c", "d"}),
	})
	if got := objects.ValueTo[[]any](several["result"]); !reflect.DeepEqual(got, []any{"b"}) {
		t.Fatalf("unexpected multi-array difference: %#v", got)
	}
	shared := performNode(t, ArrayIntersection{}, map[string]*objects.Value{
		"a": array,
		"b": objects.NewValue([]any{"a", "b"}),
		"c": objects.NewValue([]any{"c", "a", "a"}),
	})
	if got := objects.ValueTo[[]any](shared["result"]); !reflect.DeepEqual(got, []any{"a", "a"}) {
		t.Fatalf("unexpected multi-array intersection: %#v", got)
	}
	ordered := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"z": objects.NewValue([]any{"b", "c"}),
		"m": objects.NewValue([]any{"a"}),
		"a": objects.NewValue([]any{"keep", "a", "b"}),
	})
	if got := objects.ValueTo[[]any](ordered["result"]); !reflect.DeepEqual(got, []any{"keep"}) {
		t.Fatalf("field-name order did not choose the source: %#v", got)
	}
	swapped := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{"a", "d"}), "other": array,
	})
	if got := objects.ValueTo[[]any](swapped["result"]); !reflect.DeepEqual(got, []any{"d"}) {
		t.Fatalf("difference was treated as symmetric: %#v", got)
	}

	item := map[string]any{"name": "a"}
	objectsOut := performNode(t, ArrayIntersection{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{item, map[string]any{"name": "b"}, item}),
		"other": objects.NewValue([]any{map[string]any{"name": "a"}}),
	})
	if got := objects.ValueTo[[]any](objectsOut["result"]); !reflect.DeepEqual(got, []any{item, item}) {
		t.Fatalf("unexpected object intersection: %#v", got)
	}
	number := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{1}), "other": objects.NewValue([]any{1.0}),
	})
	if got := objects.ValueTo[[]any](number["result"]); len(got) != 0 {
		t.Fatalf("int and float were not treated as equal: %#v", got)
	}

	alone := performNode(t, ArrayIntersection{}, map[string]*objects.Value{
		"only": objects.NewValue([]any{"a", "b"}),
	})
	if got := objects.ValueTo[[]any](alone["result"]); !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Fatalf("single array intersection: %#v", got)
	}
	empty := performNode(t, ArrayDifference{}, nil)
	if got := objects.ValueTo[[]any](empty["result"]); len(got) != 0 {
		t.Fatalf("empty difference: %#v", got)
	}
	nonArray := performNode(t, ArrayDifference{}, map[string]*objects.Value{
		"array": objects.NewValue("nope"), "other": objects.NewValue([]any{"a"}),
	})
	if got := objects.ValueTo[[]any](nonArray["result"]); len(got) != 0 {
		t.Fatalf("non-array difference: %#v", got)
	}
}

func TestArrayInvokePredicateGraphs(t *testing.T) {
	predicate, err := (&graph.Builder{}).
		AddFuncActor("check", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			item := objects.ValueTo[string](input["item"])
			index := objects.ValueTo[int](input["index"])
			return map[string]*objects.Value{"result": objects.NewValue(item == "b" && index > 0)}, nil
		}, nil).
		SetEntry("check", nil).
		SetExit("check", nil).
		Build()
	if err != nil {
		t.Fatalf("build predicate graph: %v", err)
	}
	filterGraph, err := (&graph.Builder{}).
		AddGraphActor("predicate", func() (*graph.Graph, error) { return predicate, nil }, nil).
		AddActor("filter", ArrayFilter{Predicate: "predicate"}, nil).
		SetEntry("filter", nil).
		SetExit("filter", nil).
		Build()
	if err != nil {
		t.Fatalf("build filter graph: %v", err)
	}
	filterOutput, filterStatus := runArrayTestGraph(filterGraph, map[string]*objects.Value{
		"array": objects.NewValue([]string{"a", "b", "b"}),
	})
	if filterStatus != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected filter status: %s", filterStatus)
	}
	if got := objects.ValueTo[[]any](filterOutput["result"]); !reflect.DeepEqual(got, []any{"b", "b"}) {
		t.Fatalf("unexpected invoke filter result: %#v", got)
	}

	findGraph, err := (&graph.Builder{}).
		AddGraphActor("predicate", func() (*graph.Graph, error) { return predicate, nil }, nil).
		AddActor("find", ArrayFind{Predicate: "predicate"}, nil).
		SetEntry("find", nil).
		SetExit("find", nil).
		Build()
	if err != nil {
		t.Fatalf("build find graph: %v", err)
	}
	findOutput, findStatus := runArrayTestGraph(findGraph, map[string]*objects.Value{
		"array": objects.NewValue([]string{"a", "b", "b"}),
	})
	if findStatus != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected find status: %s", findStatus)
	}
	if !objects.ValueTo[bool](findOutput["found"]) || objects.ValueTo[int](findOutput["index"]) != 1 {
		t.Fatalf("unexpected invoke find result: %#v", findOutput)
	}
}

func runArrayTestGraph(g *graph.Graph, input map[string]*objects.Value) (map[string]*objects.Value, string) {
	var output map[string]*objects.Value
	status := ""
	_ = g.Launch(graph.Config{Input: input}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	return output, status
}

func TestArrayMapSomeEveryInvokeGraphs(t *testing.T) {
	mapper, err := (&graph.Builder{}).
		AddFuncActor("map", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue(map[string]any{
				"item":  objects.ValueTo[string](input["item"]),
				"index": objects.ValueTo[int](input["index"]),
			})}, nil
		}, nil).
		SetEntry("map", nil).
		SetExit("map", nil).
		Build()
	if err != nil {
		t.Fatalf("build mapper graph: %v", err)
	}
	mapGraph, err := (&graph.Builder{}).
		AddGraphActor("mapper", func() (*graph.Graph, error) { return mapper, nil }, nil).
		AddActor("map", ArrayMap{Mapper: "mapper"}, nil).
		SetEntry("map", nil).
		SetExit("map", nil).
		Build()
	if err != nil {
		t.Fatalf("build map graph: %v", err)
	}
	mapOutput, mapStatus := runArrayTestGraph(mapGraph, map[string]*objects.Value{
		"array": objects.NewValue([]string{"a", "b"}),
	})
	if mapStatus != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected map status: %s", mapStatus)
	}
	wantMap := []any{
		map[string]any{"item": "a", "index": 0},
		map[string]any{"item": "b", "index": 1},
	}
	if got := objects.ValueTo[[]any](mapOutput["result"]); !reflect.DeepEqual(got, wantMap) {
		t.Fatalf("unexpected map result: %#v", got)
	}

	predicate, err := (&graph.Builder{}).
		AddFuncActor("check", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"result": objects.NewValue(objects.ValueTo[string](input["item"]) != "bad")}, nil
		}, nil).
		SetEntry("check", nil).
		SetExit("check", nil).
		Build()
	if err != nil {
		t.Fatalf("build predicate graph: %v", err)
	}
	someGraph, err := (&graph.Builder{}).
		AddGraphActor("predicate", func() (*graph.Graph, error) { return predicate, nil }, nil).
		AddActor("some", ArraySome{Predicate: "predicate"}, nil).
		SetEntry("some", nil).
		SetExit("some", nil).
		Build()
	if err != nil {
		t.Fatalf("build some graph: %v", err)
	}
	someOutput, someStatus := runArrayTestGraph(someGraph, map[string]*objects.Value{
		"array": objects.NewValue([]string{"bad", "ok"}),
	})
	if someStatus != graph.RuntimeStatusCompleted || !objects.ValueTo[bool](someOutput["result"]) {
		t.Fatalf("unexpected some result: status=%s output=%#v", someStatus, someOutput)
	}
	everyGraph, err := (&graph.Builder{}).
		AddGraphActor("predicate", func() (*graph.Graph, error) { return predicate, nil }, nil).
		AddActor("every", ArrayEvery{Predicate: "predicate"}, nil).
		SetEntry("every", nil).
		SetExit("every", nil).
		Build()
	if err != nil {
		t.Fatalf("build every graph: %v", err)
	}
	everyOutput, everyStatus := runArrayTestGraph(everyGraph, map[string]*objects.Value{
		"array": objects.NewValue([]string{"ok", "bad"}),
	})
	if everyStatus != graph.RuntimeStatusCompleted || objects.ValueTo[bool](everyOutput["result"]) {
		t.Fatalf("unexpected every result: status=%s output=%#v", everyStatus, everyOutput)
	}
}

func TestArrayMapComposesNestedRequireArray(t *testing.T) {
	mapper, err := (&graph.Builder{}).
		AddFuncActor("input", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"value": input["item"]}, nil
		}, &graph.NodeOptions{Next: []string{"require"}}).
		AddActor("require", RequireStringArray{}, nil).
		SetEntry("input", nil).
		SetExit("require", nil).
		Build()
	if err != nil {
		t.Fatalf("build nested require mapper graph: %v", err)
	}
	g, err := (&graph.Builder{}).
		AddGraphActor("mapper", func() (*graph.Graph, error) { return mapper, nil }, nil).
		AddActor("map", ArrayMap{Mapper: "mapper"}, nil).
		SetEntry("map", nil).
		SetExit("map", nil).
		Build()
	if err != nil {
		t.Fatalf("build nested require map graph: %v", err)
	}
	output, status := runArrayTestGraph(g, map[string]*objects.Value{
		"array": objects.NewValue([]any{[]any{"a"}, []any{"b", "c"}}),
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected nested require status: %s", status)
	}
	want := []any{[]any{"a"}, []any{"b", "c"}}
	if got := objects.ValueTo[[]any](output["result"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected nested require result: %#v", got)
	}

	_, failedStatus := runArrayTestGraph(g, map[string]*objects.Value{
		"array": objects.NewValue([]any{[]any{"a"}, []any{"b", 2}}),
	})
	if failedStatus != graph.RuntimeStatusNodeFailed {
		t.Fatalf("nested require should fail invalid inner item, got status %s", failedStatus)
	}
}

func TestArrayReduceInvokesReducerGraph(t *testing.T) {
	reducer, err := (&graph.Builder{}).
		AddFuncActor("append", func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			state := objects.ValueTo[[]any](input["state"])
			item := objects.ValueTo[string](input["item"])
			index := objects.ValueTo[int](input["index"])
			return map[string]*objects.Value{"result": objects.NewValue(append(state, map[string]any{"item": item, "index": index}))}, nil
		}, nil).
		SetEntry("append", nil).
		SetExit("append", nil).
		Build()
	if err != nil {
		t.Fatalf("build reducer graph: %v", err)
	}
	g, err := (&graph.Builder{}).
		AddGraphActor("reducer", func() (*graph.Graph, error) { return reducer, nil }, nil).
		AddActor("reduce", ArrayReduce{Reducer: "reducer"}, nil).
		SetEntry("reduce", nil).
		SetExit("reduce", nil).
		Build()
	if err != nil {
		t.Fatalf("build reduce graph: %v", err)
	}
	output, status := runArrayTestGraph(g, map[string]*objects.Value{
		"array":   objects.NewValue([]string{"a", "b"}),
		"initial": objects.NewValue([]any{}),
	})
	if status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected reduce status: %s", status)
	}
	want := []any{
		map[string]any{"item": "a", "index": 0},
		map[string]any{"item": "b", "index": 1},
	}
	if got := objects.ValueTo[[]any](output["result"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected reduce result: %#v", got)
	}
}

func TestArrayWhereNodesUseJSONPaths(t *testing.T) {
	messages := []map[string]any{
		{"role": "user", "type": "text", "status": 2},
		{"role": "assistant", "type": "tool", "status": 1},
		{"role": "assistant", "type": "text", "status": 2, "toolCall": map[string]any{"id": "call"}, "meta": map[string]any{"items": []any{map[string]any{"name.with.dot": "hit"}}}},
		{"role": "assistant", "type": "text", "status": 2, "meta": map[string]any{"items": []any{map[string]any{"name.with.dot": "hit"}}}},
	}

	filtered := performNode(t, ArrayFilterWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(messages),
		"where": objects.NewValue(map[string]any{"role": "assistant", "status": 2}),
	})
	if got := objects.ValueTo[[]any](filtered["result"]); len(got) != 2 {
		t.Fatalf("unexpected filtered result: %#v", got)
	}

	found := performNode(t, ArrayFindWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(messages),
		"where": objects.NewValue(map[string]any{"$.meta.items[0]['name.with.dot']": "hit"}),
	})
	if !objects.ValueTo[bool](found["found"]) || objects.ValueTo[int](found["index"]) != 2 {
		t.Fatalf("unexpected find result: %#v", found)
	}

	missing := performNode(t, ArrayFindWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(messages),
		"where": objects.NewValue(map[string]any{"toolCall.name": "missing"}),
	})
	if objects.ValueTo[bool](missing["found"]) || objects.ValueTo[int](missing["index"]) != -1 {
		t.Fatalf("unexpected missing result: %#v", missing)
	}
}

func TestArrayWhereNodesMatchPrimitiveItems(t *testing.T) {
	items := []any{"a", "b", 2, nil, "b"}

	filtered := performNode(t, ArrayFilterWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"$": "b"}),
	})
	if got := objects.ValueTo[[]any](filtered["result"]); !reflect.DeepEqual(got, []any{"b", "b"}) {
		t.Fatalf("unexpected primitive filter result: %#v", got)
	}

	found := performNode(t, ArrayFindWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"$": 2}),
	})
	if !objects.ValueTo[bool](found["found"]) || objects.ValueTo[int](found["index"]) != 2 {
		t.Fatalf("unexpected primitive find result: %#v", found)
	}
	some := performNode(t, ArraySomeWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"$": 2}),
	})
	if !objects.ValueTo[bool](some["result"]) {
		t.Fatalf("expected primitive some result")
	}

	every := performNode(t, ArrayEveryWhere{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{"b", "b"}),
		"where": objects.NewValue(map[string]any{"$": "b"}),
	})
	if !objects.ValueTo[bool](every["result"]) {
		t.Fatalf("expected primitive every result")
	}

	notEvery := performNode(t, ArrayEveryWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"$": "b"}),
	})
	if objects.ValueTo[bool](notEvery["result"]) {
		t.Fatalf("unexpected primitive every result")
	}

	emptyEvery := performNode(t, ArrayEveryWhere{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{}),
		"where": objects.NewValue(map[string]any{"$": "b"}),
	})
	if !objects.ValueTo[bool](emptyEvery["result"]) {
		t.Fatalf("expected empty every result")
	}
}

func TestArrayWhereNodesMatchArrayItems(t *testing.T) {
	items := []any{
		[]any{"a", 1},
		[]any{"b", 2},
		map[string]any{"value": []any{"b", 3}},
	}

	filtered := performNode(t, ArrayFilterWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"$[0]": "b"}),
	})
	if got := objects.ValueTo[[]any](filtered["result"]); !reflect.DeepEqual(got, []any{[]any{"b", 2}}) {
		t.Fatalf("unexpected array-item filter result: %#v", got)
	}

	found := performNode(t, ArrayFindWhere{}, map[string]*objects.Value{
		"array": objects.NewValue(items),
		"where": objects.NewValue(map[string]any{"value[1]": 3}),
	})
	if !objects.ValueTo[bool](found["found"]) || objects.ValueTo[int](found["index"]) != 2 {
		t.Fatalf("unexpected nested array find result: %#v", found)
	}
}

func TestArrayNodesRejectInvalidInput(t *testing.T) {
	requireNodeError(t, ArrayGetItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{}), "index": objects.NewValue(0),
	}, "out of range")
	requireNodeError(t, ArraySlice{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{1}), "start": objects.NewValue(1), "end": objects.NewValue(0),
	}, "out of range")
	requireNodeError(t, ArraySetItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{}), "index": objects.NewValue(0), "value": objects.NewValue(nil),
	}, "out of range")
	length := performNode(t, ArrayLength{}, map[string]*objects.Value{"value": objects.NewValue("nope")})
	if got := objects.ValueTo[float64](length["result"]); got != 0 {
		t.Fatalf("non-array length: %v", got)
	}
	kept := performNode(t, ArrayDeleteItem{}, map[string]*objects.Value{
		"array": objects.NewValue([]any{"a"}), "index": objects.NewValue(-1),
	})
	if got := objects.ValueTo[[]any](kept["result"]); !reflect.DeepEqual(got, []any{"a"}) {
		t.Fatalf("unexpected missing delete result: %#v", got)
	}
}

func TestArraySliceEndPointer(t *testing.T) {
	array := objects.NewValue([]any{"a", "b", "c"})
	zero := 0.0
	two := 2.0

	empty := performNode(t, ArraySlice{End: &zero}, map[string]*objects.Value{"array": array})
	if got := objects.ValueTo[[]any](empty["result"]); len(got) != 0 {
		t.Fatalf("end 0: %#v", got)
	}
	head := performNode(t, ArraySlice{End: &two}, map[string]*objects.Value{"array": array})
	if got := objects.ValueTo[[]any](head["result"]); !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Fatalf("end 2: %#v", got)
	}
	overridden := performNode(t, ArraySlice{End: &two}, map[string]*objects.Value{
		"array": array, "end": objects.NewValue(1),
	})
	if got := objects.ValueTo[[]any](overridden["result"]); !reflect.DeepEqual(got, []any{"a"}) {
		t.Fatalf("input end: %#v", got)
	}
	cleared := performNode(t, ArraySlice{End: &two}, map[string]*objects.Value{
		"array": array, "end": nil,
	})
	if got := objects.ValueTo[[]any](cleared["result"]); !reflect.DeepEqual(got, []any{"a", "b"}) {
		t.Fatalf("nil end uses the field: %#v", got)
	}
	open := performNode(t, ArraySlice{}, map[string]*objects.Value{
		"array": array, "end": nil,
	})
	if got := objects.ValueTo[[]any](open["result"]); !reflect.DeepEqual(got, []any{"a", "b", "c"}) {
		t.Fatalf("nil end with no field: %#v", got)
	}
}

func TestArraySliceAndSplitGoArray(t *testing.T) {
	array := [3]int{1, 2, 3}
	sliced := performNode(t, ArraySlice{}, map[string]*objects.Value{
		"array": objects.NewValue(array), "start": objects.NewValue(1), "end": objects.NewValue(3),
	})
	if got := objects.ValueTo[[]any](sliced["result"]); !reflect.DeepEqual(got, []any{2, 3}) {
		t.Fatalf("slice: %#v", got)
	}
	split := performNode(t, ArraySplit{}, map[string]*objects.Value{
		"array": objects.NewValue(array), "index": objects.NewValue(1),
	})
	if left := objects.ValueTo[[]any](split["left"]); !reflect.DeepEqual(left, []any{1}) {
		t.Fatalf("left: %#v", left)
	}
	if right := objects.ValueTo[[]any](split["right"]); !reflect.DeepEqual(right, []any{2, 3}) {
		t.Fatalf("right: %#v", right)
	}
}
