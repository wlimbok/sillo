package base

import (
	"reflect"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestObjectNodes(t *testing.T) {
	made := performNode(t, ObjectFrom{}, map[string]*objects.Value{
		"name": objects.NewValue("limbo"),
		"meta": objects.NewValue(map[string]any{"version": 1}),
	})
	object := objects.ValueTo[map[string]any](made["result"])
	if object["name"] != "limbo" {
		t.Fatalf("unexpected object: %#v", object)
	}

	expanded := performNode(t, ObjectExpand{}, map[string]*objects.Value{"object": made["result"]})
	if objects.ValueTo[string](expanded["name"]) != "limbo" || !reflect.DeepEqual(objects.ValueTo[map[string]any](expanded["meta"]), map[string]any{"version": 1}) {
		t.Fatalf("unexpected expanded object: %#v", expanded)
	}

	got := performNode(t, ObjectGetField{}, map[string]*objects.Value{
		"object": made["result"], "key": objects.NewValue("name"),
	})
	if value := objects.ValueTo[string](got["result"]); value != "limbo" {
		t.Fatalf("unexpected field: %q", value)
	}

	got = performNode(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(map[string]*objects.Value{"items": objects.NewValue([]any{"a", "b"})}), "key": objects.NewValue("items"),
	})
	if value := objects.ValueTo[[]any](got["result"]); !reflect.DeepEqual(value, []any{"a", "b"}) {
		t.Fatalf("unexpected value field: %#v", value)
	}

	keys := performNode(t, ObjectGetKeys{}, map[string]*objects.Value{"object": made["result"]})
	if got := objects.ValueTo[[]string](keys["result"]); !reflect.DeepEqual(got, []string{"meta", "name"}) {
		t.Fatalf("unexpected object keys: %#v", got)
	}
	values := performNode(t, ObjectGetValues{}, map[string]*objects.Value{"object": made["result"]})
	if got := objects.ValueTo[[]any](values["result"]); !reflect.DeepEqual(got, []any{map[string]any{"version": 1}, "limbo"}) {
		t.Fatalf("unexpected object values: %#v", got)
	}

	entries := performNode(t, ObjectEntries{}, map[string]*objects.Value{"object": made["result"]})
	if got := objects.ValueTo[[]any](entries["result"]); !reflect.DeepEqual(got, []any{
		map[string]any{"key": "meta", "value": map[string]any{"version": 1}},
		map[string]any{"key": "name", "value": "limbo"},
	}) {
		t.Fatalf("unexpected object entries: %#v", got)
	}
	fromEntries := performNode(t, ObjectFromEntries{}, map[string]*objects.Value{
		"entries": objects.NewValue([]any{
			map[string]any{"key": "a", "value": 1},
			[]any{"b", 2},
			[]any{"a", 3},
		}),
	})
	if got := objects.ValueTo[map[string]any](fromEntries["result"]); !reflect.DeepEqual(got, map[string]any{"a": 3, "b": 2}) {
		t.Fatalf("unexpected object from entries: %#v", got)
	}

	picked := performNode(t, ObjectPickFields{}, map[string]*objects.Value{
		"object": made["result"], "keys": objects.NewValue([]string{"name", "missing"}),
	})
	if got := objects.ValueTo[map[string]any](picked["result"]); !reflect.DeepEqual(got, map[string]any{"name": "limbo"}) {
		t.Fatalf("unexpected pick result: %#v", got)
	}

	has := performNode(t, ObjectHasField{}, map[string]*objects.Value{
		"object": made["result"], "key": objects.NewValue("meta"),
	})
	if !objects.ValueTo[bool](has["result"]) {
		t.Fatalf("expected object field to exist")
	}
	missing := performNode(t, ObjectHasField{}, map[string]*objects.Value{
		"object": made["result"], "key": objects.NewValue("missing"),
	})
	if objects.ValueTo[bool](missing["result"]) {
		t.Fatalf("unexpected object field hit")
	}

	set := performNode(t, ObjectSetField{}, map[string]*objects.Value{
		"object": made["result"], "key": objects.NewValue("name"), "value": objects.NewValue("workflow"),
	})
	deleted := performNode(t, ObjectDeleteField{}, map[string]*objects.Value{
		"object": set["result"], "key": objects.NewValue("meta"),
	})
	if value := objects.ValueTo[map[string]any](deleted["result"]); !reflect.DeepEqual(value, map[string]any{"name": "workflow"}) {
		t.Fatalf("unexpected delete result: %#v", value)
	}

	setFields := performNode(t, ObjectSetFields{}, map[string]*objects.Value{
		"object": made["result"], "fields": objects.NewValue(map[string]any{"name": "workflow", "extra": true}),
	})
	deletedFields := performNode(t, ObjectDeleteFields{}, map[string]*objects.Value{
		"object": setFields["result"], "keys": objects.NewValue([]string{"meta", "missing"}),
	})
	if value := objects.ValueTo[map[string]any](deletedFields["result"]); !reflect.DeepEqual(value, map[string]any{"name": "workflow", "extra": true}) {
		t.Fatalf("unexpected delete fields result: %#v", value)
	}

	merged := performNode(t, ObjectMerge{}, map[string]*objects.Value{
		"left":  objects.NewValue(map[string]any{"a": 1, "shared": "left"}),
		"right": objects.NewValue(map[string]any{"b": 2, "shared": "right"}),
	})
	value := objects.ValueTo[map[string]any](merged["result"])
	if value["a"] != 1 || value["b"] != 2 || value["shared"] != "right" {
		t.Fatalf("unexpected merge result: %#v", value)
	}
}

func TestObjectNodesReadStructFieldsAndWriteValueObject(t *testing.T) {
	type config struct {
		Name  string
		Count int
	}

	input := config{Name: "limbo", Count: 2}
	field := performNode(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("Count"),
	})
	if got := objects.ValueTo[int](field["result"]); got != 2 {
		t.Fatalf("unexpected struct field: %d", got)
	}

	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("count"),
	}, "does not exist")
	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue(""),
	}, "does not exist")
	emptyPath := performNode(t, ValueGetPath{}, map[string]*objects.Value{
		"value": objects.NewValue(input), "path": objects.NewValue("['']"),
	})
	if got := objects.ValueTo[any](emptyPath["result"]); got != nil {
		t.Fatalf("empty key path: %#v", got)
	}

	keys := performNode(t, ObjectGetKeys{}, map[string]*objects.Value{"object": objects.NewValue(input)})
	if got := objects.ValueTo[[]string](keys["result"]); !reflect.DeepEqual(got, []string{"Count", "Name"}) {
		t.Fatalf("unexpected struct keys: %#v", got)
	}

	expanded := performNode(t, ObjectExpand{}, map[string]*objects.Value{"object": objects.NewValue(input)})
	if objects.ValueTo[string](expanded["Name"]) != "limbo" || objects.ValueTo[int](expanded["Count"]) != 2 {
		t.Fatalf("unexpected expanded struct: %#v", expanded)
	}

	set := performNode(t, ObjectSetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("Count"), "value": objects.NewValue(3),
	})
	if got := objects.ValueTo[map[string]any](set["result"]); !reflect.DeepEqual(got, map[string]any{"Count": 3, "Name": "limbo"}) {
		t.Fatalf("unexpected value object set result: %#v", got)
	}
}

func TestObjectNodesReadStructFieldsByJSONTag(t *testing.T) {
	type config struct {
		DisplayName string `json:"display_name"`
		Hidden      string `json:"-"`
	}

	input := config{DisplayName: "limbo", Hidden: "ignored"}
	field := performNode(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("display_name"),
	})
	if got := objects.ValueTo[string](field["result"]); got != "limbo" {
		t.Fatalf("unexpected json tag struct field: %q", got)
	}

	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("hidden"),
	}, "does not exist")
	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("Hidden"),
	}, "does not exist")
	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("DisplayName"),
	}, "does not exist")

	keys := performNode(t, ObjectGetKeys{}, map[string]*objects.Value{"object": objects.NewValue(input)})
	if got := objects.ValueTo[[]string](keys["result"]); !reflect.DeepEqual(got, []string{"display_name"}) {
		t.Fatalf("unexpected json tag keys: %#v", got)
	}
	deleted := performNode(t, ObjectDeleteField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("display_name"),
	})
	if got := objects.ValueTo[map[string]any](deleted["result"]); len(got) != 0 {
		t.Fatalf("unexpected json tag delete: %#v", got)
	}
	set := performNode(t, ObjectSetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("display_name"), "value": objects.NewValue("other"),
	})
	if got := objects.ValueTo[map[string]any](set["result"]); !reflect.DeepEqual(got, map[string]any{"display_name": "other"}) {
		t.Fatalf("unexpected json tag set: %#v", got)
	}
	length := performNode(t, LengthOf{}, map[string]*objects.Value{"value": objects.NewValue(input)})
	if got := objects.ValueTo[int](length["result"]); got != 1 {
		t.Fatalf("unexpected json tag length: %d", got)
	}
	type onlyHidden struct {
		Hidden string `json:"-"`
	}
	emptyLength := performNode(t, LengthOf{}, map[string]*objects.Value{"value": objects.NewValue(onlyHidden{Hidden: "secret"})})
	if got := objects.ValueTo[int](emptyLength["result"]); got != 0 {
		t.Fatalf("hidden-only length: %d", got)
	}
}

func TestObjectNodesRejectInvalidInput(t *testing.T) {
	requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(map[string]any{}), "key": objects.NewValue("missing"),
	}, "does not exist")
	requireNodeError(t, ObjectSetField{}, map[string]*objects.Value{
		"object": objects.NewValue([]any{}), "key": objects.NewValue("x"), "value": objects.NewValue(1),
	}, "must be of type object")
}

func TestObjectNodesDoNotExposeEmbeddedFields(t *testing.T) {
	type Inner struct {
		Name string `json:"label"`
		A    int
	}
	type Outer struct{ *Inner }
	input := Outer{Inner: &Inner{Name: "n", A: 4}}

	for _, key := range []string{"A", "a", "Name", "name", "label"} {
		requireNodeError(t, ObjectGetField{}, map[string]*objects.Value{
			"object": objects.NewValue(input), "key": objects.NewValue(key),
		}, "does not exist")
		path := performNode(t, ValueGetPath{}, map[string]*objects.Value{
			"value": objects.NewValue(input), "path": objects.NewValue(key),
		})
		if got := objects.ValueTo[any](path["result"]); got != nil {
			t.Fatalf("path %s: %#v", key, got)
		}
	}
	field := performNode(t, ObjectGetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("Inner"),
	})
	inner := objects.ValueTo[*Inner](field["result"])
	if inner == nil || inner.A != 4 || inner.Name != "n" {
		t.Fatalf("embed field: %#v", field["result"])
	}
	keys := performNode(t, ObjectGetKeys{}, map[string]*objects.Value{"object": objects.NewValue(input)})
	if got := objects.ValueTo[[]string](keys["result"]); !reflect.DeepEqual(got, []string{"Inner"}) {
		t.Fatalf("keys: %#v", got)
	}
	set := performNode(t, ObjectSetField{}, map[string]*objects.Value{
		"object": objects.NewValue(input), "key": objects.NewValue("note"), "value": objects.NewValue("x"),
	})
	got := objects.ValueTo[map[string]any](set["result"])
	if got["note"] != "x" || len(got) != 2 {
		t.Fatalf("set: %#v", got)
	}
}
