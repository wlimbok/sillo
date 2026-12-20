package ai

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestLocalToolDefsUseNodeName(t *testing.T) {
	for _, actor := range []graph.Actor{
		ReadFileToolDef{},
		WriteFileToolDef{},
		EditFileToolDef{},
		LocalBashToolDef{},
	} {
		definition := runToolDefinition(t, "workspace", actor)
		if definition.Name != "workspace" || definition.InputSchema == nil || definition.InputSchema["additionalProperties"] != false {
			t.Fatalf("unexpected tool definition: %#v", definition)
		}
		if strings.Contains(definition.Description, "ReadFile") || strings.Contains(definition.Description, "EditFile") {
			t.Fatalf("description uses a name the model is not given: %s", definition.Description)
		}
	}
	output, err := (ReadFileToolDef{Name: "customRead"}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build configured ReadFile definition: %v", err)
	}
	if got := objects.ValueTo[spec.ToolDef](output["toolDef"]).Name; got != "customRead" {
		t.Fatalf("unexpected configured name: %q", got)
	}
}

func TestLocalFileNodes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "note.txt")
	wrote := localParts(t, WriteFile{}, fmt.Sprintf(`{"file_path":%q,"content":"hello"}`, path))
	if !strings.Contains(wrote, "Wrote ") {
		t.Fatalf("unexpected write result: %q", wrote)
	}
	read := localParts(t, ReadFile{}, fmt.Sprintf(`{"file_path":%q}`, path))
	if !strings.Contains(read, "hello") {
		t.Fatalf("unexpected read result: %q", read)
	}
	edited := localParts(t, EditFile{}, fmt.Sprintf(`{"file_path":%q,"old_string":"hello","new_string":"world"}`, path))
	if !strings.Contains(edited, "Updated ") {
		t.Fatalf("unexpected edit result: %q", edited)
	}
	again := localParts(t, ReadFile{}, fmt.Sprintf(`{"file_path":%q}`, path))
	if !strings.Contains(again, "world") || strings.Contains(again, "hello") {
		t.Fatalf("edit was not visible: %q", again)
	}
}

func TestLocalBashNode(t *testing.T) {
	got := localParts(t, LocalBash{}, `{"command":"echo hi"}`)
	if got != "exit:0\nstdout:hi\nstderr:" {
		t.Fatalf("unexpected command result: %q", got)
	}
}

func TestLocalNodeKeepsToolFailureInParts(t *testing.T) {
	got := localParts(t, ReadFile{}, `{"file_path":"/missing"}`)
	if !strings.HasPrefix(got, "error:") {
		t.Fatalf("tool failure became something else: %q", got)
	}
}

func TestLocalNodeRejectsArgumentType(t *testing.T) {
	_, err := (ReadFile{}).Perform(context.Background(), map[string]*objects.Value{
		"arguments": objects.NewValue(1),
	})
	if err == nil || !strings.Contains(err.Error(), "arguments") {
		t.Fatalf("unexpected type error: %v", err)
	}
}

func localParts(t *testing.T, actor graph.Actor, arguments string, extra ...map[string]*objects.Value) string {
	t.Helper()
	input := map[string]*objects.Value{"arguments": objects.NewValue(arguments)}
	for _, more := range extra {
		for key, value := range more {
			input[key] = value
		}
	}
	output, err := actor.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("perform: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](output[partsKey])
	if len(parts) != 1 {
		t.Fatalf("unexpected parts: %#v", parts)
	}
	return parts[0].Content
}

func TestLocalNodeRoots(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret")
	if err := os.WriteFile(secret, []byte("nope"), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(inside, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := localParts(t, ReadFile{Roots: []string{dir}}, fmt.Sprintf(`{"file_path":%q}`, secret)); !strings.Contains(got, "not allowed") || strings.Contains(got, "nope") {
		t.Fatalf("outside: %s", got)
	}
	if got := localParts(t, ReadFile{}, fmt.Sprintf(`{"file_path":%q}`, secret)); !strings.Contains(got, "nope") || strings.Contains(got, "not allowed") {
		t.Fatalf("empty roots: %s", got)
	}
	if got := localParts(t, ReadFile{Roots: []string{dir}}, fmt.Sprintf(`{"file_path":%q}`, secret), map[string]*objects.Value{
		"roots": objects.NewValue([]string{}),
	}); !strings.Contains(got, "nope") || strings.Contains(got, "not allowed") {
		t.Fatalf("input clears roots: %s", got)
	}
	if got := localParts(t, ReadFile{}, fmt.Sprintf(`{"file_path":%q}`, secret), map[string]*objects.Value{
		"roots": objects.NewValue([]string{dir}),
	}); !strings.Contains(got, "not allowed") || strings.Contains(got, "nope") {
		t.Fatalf("input roots: %s", got)
	}
	if got := localParts(t, ReadFile{Roots: []string{dir}}, fmt.Sprintf(`{"file_path":%q}`, inside)); !strings.Contains(got, "hello") {
		t.Fatalf("inside: %s", got)
	}
	resolvedOutside, err := filepath.EvalSymlinks(outside)
	if err != nil {
		t.Fatal(err)
	}
	if got := localParts(t, LocalBash{Dir: dir}, `{"command":"pwd"}`, map[string]*objects.Value{
		"dir": objects.NewValue(outside),
	}); !strings.Contains(got, outside) && !strings.Contains(got, resolvedOutside) {
		t.Fatalf("input dir: %s", got)
	}
}
