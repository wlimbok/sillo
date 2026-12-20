package base

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestPathAbs(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	empty := performNode(t, PathAbs{}, map[string]*objects.Value{"path": objects.NewValue("")})
	if got := objects.ValueTo[string](empty["result"]); got != wd {
		t.Fatalf("empty path: %q", got)
	}
	omitted := performNode(t, PathAbs{}, nil)
	if got := objects.ValueTo[string](omitted["result"]); got != wd {
		t.Fatalf("omitted path: %q", got)
	}
	relative := performNode(t, PathAbs{}, map[string]*objects.Value{"path": objects.NewValue("a")})
	wantRelative, err := filepath.Abs("a")
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](relative["result"]); got != wantRelative {
		t.Fatalf("relative path: %q", got)
	}
	absolute := t.TempDir()
	gotAbsolute := performNode(t, PathAbs{}, map[string]*objects.Value{"path": objects.NewValue(absolute + string(filepath.Separator))})
	wantAbsolute, err := filepath.Abs(absolute + string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](gotAbsolute["result"]); got != wantAbsolute {
		t.Fatalf("absolute path: %q", got)
	}
	parent := performNode(t, PathAbs{}, map[string]*objects.Value{"path": objects.NewValue("..")})
	wantParent, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](parent["result"]); got != wantParent {
		t.Fatalf("parent path: %q", got)
	}
	wrongType := performNode(t, PathAbs{}, map[string]*objects.Value{"path": objects.NewValue(1)})
	wantEmpty, err := filepath.Abs("")
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](wrongType["result"]); got != wantEmpty {
		t.Fatalf("wrong-type path: %q", got)
	}
}
