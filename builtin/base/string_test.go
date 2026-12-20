package base

import (
	"reflect"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestStringNodes(t *testing.T) {
	concat := performNode(t, StringConcat{}, map[string]*objects.Value{"left": objects.NewValue("hello"), "right": objects.NewValue(" world")})
	trimmed := performNode(t, StringTrim{}, map[string]*objects.Value{"value": objects.NewValue("  hello  ")})
	replaced := performNode(t, StringReplace{}, map[string]*objects.Value{
		"value": objects.NewValue("a-b-a"), "old": objects.NewValue("a"), "new": objects.NewValue("x"),
	})
	split := performNode(t, StringSplit{}, map[string]*objects.Value{"value": objects.NewValue("a,b,c"), "separator": objects.NewValue(",")})
	joined := performNode(t, StringJoin{}, map[string]*objects.Value{"values": split["result"], "separator": objects.NewValue("|")})

	if got := objects.ValueTo[string](concat["result"]); got != "hello world" {
		t.Fatalf("unexpected concat: %q", got)
	}
	ordered := performNode(t, StringConcat{}, map[string]*objects.Value{
		"right": objects.NewValue("c"),
		"left":  objects.NewValue("a"),
		"mid":   objects.NewValue("b"),
	})
	if got := objects.ValueTo[string](ordered["result"]); got != "abc" {
		t.Fatalf("unexpected field-name concat: %q", got)
	}
	onlyLeft := performNode(t, StringConcat{}, map[string]*objects.Value{"left": objects.NewValue("a")})
	if got := objects.ValueTo[string](onlyLeft["result"]); got != "a" {
		t.Fatalf("unexpected single-side concat: %q", got)
	}
	empty := performNode(t, StringConcat{}, nil)
	if got := objects.ValueTo[string](empty["result"]); got != "" {
		t.Fatalf("empty concat returned %q", got)
	}
	if got := objects.ValueTo[string](trimmed["result"]); got != "hello" {
		t.Fatalf("unexpected trim: %q", got)
	}
	if got := objects.ValueTo[string](replaced["result"]); got != "x-b-x" {
		t.Fatalf("unexpected replace: %q", got)
	}
	if got := objects.ValueTo[[]string](split["result"]); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("unexpected split: %#v", got)
	}
	if got := objects.ValueTo[string](joined["result"]); got != "a|b|c" {
		t.Fatalf("unexpected join: %q", got)
	}
}

func TestStringNodesRejectInvalidInput(t *testing.T) {
	concatenated := performNode(t, StringConcat{}, map[string]*objects.Value{
		"left": objects.NewValue("a"), "right": objects.NewValue(1),
	})
	if got := objects.ValueTo[string](concatenated["result"]); got != "a" {
		t.Fatalf("wrong-type concat: %q", got)
	}
	joinedWrong := performNode(t, StringJoin{}, map[string]*objects.Value{
		"values": objects.NewValue([]any{"a", 1}), "separator": objects.NewValue(","),
	})
	if got := objects.ValueTo[string](joinedWrong["result"]); got != "a," {
		t.Fatalf("wrong-type join item: %q", got)
	}
}
