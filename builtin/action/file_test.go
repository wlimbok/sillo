package action_test

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/builtin/action"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/ir"
)

func TestFileReadReturnsSelectedText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := performAction(t, action.FileRead{}, map[string]*objects.Value{
		"path": objects.NewValue(path),
	})
	if objects.ValueTo[string](output["content"]) != "a\nb\nc\n" || objects.ValueTo[string](output["encoding"]) != "text" {
		t.Fatalf("content = %q encoding = %q", objects.ValueTo[string](output["content"]), objects.ValueTo[string](output["encoding"]))
	}
	output = performAction(t, action.FileRead{Offset: 2}, map[string]*objects.Value{
		"path":  objects.NewValue(path),
		"limit": objects.NewValue(1),
	})
	if objects.ValueTo[string](output["content"]) != "b\n" {
		t.Fatalf("slice = %q", objects.ValueTo[string](output["content"]))
	}
	output = performAction(t, action.FileRead{Offset: 5}, map[string]*objects.Value{
		"path":   objects.NewValue(path),
		"offset": objects.NewValue(0),
	})
	if objects.ValueTo[string](output["content"]) != "a\nb\nc\n" {
		t.Fatalf("zero offset = %q", objects.ValueTo[string](output["content"]))
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	output = performAction(t, action.FileRead{}, map[string]*objects.Value{
		"path": objects.NewValue(empty),
	})
	if objects.ValueTo[string](output["content"]) != "" {
		t.Fatalf("empty = %q", objects.ValueTo[string](output["content"]))
	}
}

func TestFileReadRejectsBadPathAndText(t *testing.T) {
	dir := t.TempDir()
	_, err := (action.FileRead{Path: filepath.Join(dir, "missing.txt")}).Perform(context.Background(), nil)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	_, err = (action.FileRead{}).Perform(context.Background(), map[string]*objects.Value{
		"path": objects.NewValue(dir),
	})
	if err == nil || !strings.Contains(err.Error(), "path is a directory") {
		t.Fatalf("directory: %v", err)
	}
	_, err = (action.FileRead{Path: filepath.Join(dir, "kept.txt")}).Perform(context.Background(), map[string]*objects.Value{
		"path": objects.NewValue("  "),
	})
	if err == nil || !strings.Contains(err.Error(), `input "path" is required`) {
		t.Fatalf("blank path: %v", err)
	}
	note := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(note, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = (action.FileRead{}).Perform(context.Background(), map[string]*objects.Value{
		"path":   objects.NewValue(note),
		"offset": objects.NewValue(3),
	})
	if err == nil || !strings.Contains(err.Error(), "past the end") {
		t.Fatalf("offset: %v", err)
	}
	output, err := (action.FileRead{}).Perform(context.Background(), map[string]*objects.Value{
		"path":   objects.NewValue(note),
		"offset": objects.NewValue(1.5),
	})
	if err != nil || objects.ValueTo[string](output["content"]) != "a\n" {
		t.Fatalf("truncated offset: content=%q err=%v", objects.ValueTo[string](output["content"]), err)
	}
	output, err = (action.FileRead{}).Perform(context.Background(), map[string]*objects.Value{
		"path":   objects.NewValue(note),
		"offset": objects.NewValue(-2),
	})
	if err != nil || objects.ValueTo[string](output["content"]) != "a\n" {
		t.Fatalf("negative offset: content=%q err=%v", objects.ValueTo[string](output["content"]), err)
	}
}

func TestFileReadReturnsBase64(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "picture.bin")
	raw := []byte{0xff, 0xfe}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	output := performAction(t, action.FileRead{}, map[string]*objects.Value{
		"path": objects.NewValue(path),
	})
	if objects.ValueTo[string](output["encoding"]) != "base64" || objects.ValueTo[string](output["content"]) != base64.StdEncoding.EncodeToString(raw) {
		t.Fatalf("output = %#v", output)
	}
	_, err := (action.FileRead{}).Perform(context.Background(), map[string]*objects.Value{
		"path":   objects.NewValue(path),
		"offset": objects.NewValue(1),
	})
	if err == nil || !strings.Contains(err.Error(), "offset and limit require text") {
		t.Fatalf("line window: %v", err)
	}
}

func TestFileReadResolvesRelativePath(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	output := performAction(t, action.FileRead{}, map[string]*objects.Value{
		"path": objects.NewValue("note.txt"),
	})
	if objects.ValueTo[string](output["content"]) != "inside" {
		t.Fatalf("content = %q", objects.ValueTo[string](output["content"]))
	}
}

func TestFileWriteCreatesAndOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", "note.txt")
	output := performAction(t, action.FileWrite{Content: "from-node"}, map[string]*objects.Value{
		"path": objects.NewValue(path),
	})
	if objects.ValueTo[string](output["path"]) != path {
		t.Fatalf("path = %q", objects.ValueTo[string](output["path"]))
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "from-node" {
		t.Fatalf("body = %q err = %v", body, err)
	}
	output = performAction(t, action.FileWrite{}, map[string]*objects.Value{
		"path":    objects.NewValue(path),
		"content": objects.NewValue(""),
	})
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "" || objects.ValueTo[string](output["path"]) != path {
		t.Fatalf("empty body = %q err = %v", body, err)
	}
	_, err = (action.FileWrite{Content: "x"}).Perform(context.Background(), map[string]*objects.Value{
		"path": objects.NewValue(dir),
	})
	if err == nil || !strings.Contains(err.Error(), "path is a directory") {
		t.Fatalf("directory: %v", err)
	}
	raw := []byte{0x89, 0x50, 0x4e, 0x47}
	encoded := base64.StdEncoding.EncodeToString(raw)
	output = performAction(t, action.FileWrite{Encoding: "base64"}, map[string]*objects.Value{
		"path":    objects.NewValue(path),
		"content": objects.NewValue(encoded),
	})
	body, err = os.ReadFile(path)
	if err != nil || string(body) != string(raw) || objects.ValueTo[string](output["path"]) != path {
		t.Fatalf("decoded = %x err = %v", body, err)
	}
	output = performAction(t, action.FileWrite{Encoding: "base64"}, map[string]*objects.Value{
		"path":     objects.NewValue(path),
		"content":  objects.NewValue(encoded),
		"encoding": objects.NewValue("text"),
	})
	body, err = os.ReadFile(path)
	if err != nil || string(body) != encoded {
		t.Fatalf("literal = %q err = %v", body, err)
	}
	output = performAction(t, action.FileWrite{}, map[string]*objects.Value{
		"path":     objects.NewValue(path),
		"content":  objects.NewValue(""),
		"encoding": objects.NewValue("base64"),
	})
	body, err = os.ReadFile(path)
	if err != nil || len(body) != 0 {
		t.Fatalf("empty base64 = %q err = %v", body, err)
	}
	_, err = (action.FileWrite{}).Perform(context.Background(), map[string]*objects.Value{
		"path":     objects.NewValue(path),
		"content":  objects.NewValue("data:image/png;base64," + encoded),
		"encoding": objects.NewValue("base64"),
	})
	if err == nil || !strings.Contains(err.Error(), `input "content" is not valid base64`) {
		t.Fatalf("data url: %v", err)
	}
	_, err = (action.FileWrite{}).Perform(context.Background(), map[string]*objects.Value{
		"path":     objects.NewValue(path),
		"encoding": objects.NewValue("hex"),
	})
	if err == nil || !strings.Contains(err.Error(), `input "encoding" must be text or base64`) {
		t.Fatalf("encoding: %v", err)
	}
}

func TestFileEditReplacesExactText(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("a a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := (action.FileEdit{ReplaceAll: true}).Perform(context.Background(), map[string]*objects.Value{
		"path":       objects.NewValue(path),
		"oldString":  objects.NewValue("a"),
		"newString":  objects.NewValue("A"),
		"replaceAll": objects.NewValue(false),
	})
	if err == nil || !strings.Contains(err.Error(), "oldString is not unique: 2 matches") {
		t.Fatalf("unique: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "a a\n" {
		t.Fatalf("unchanged = %q err = %v", body, err)
	}
	output := performAction(t, action.FileEdit{ReplaceAll: true}, map[string]*objects.Value{
		"path":      objects.NewValue(path),
		"oldString": objects.NewValue("a"),
		"newString": objects.NewValue("A"),
	})
	if objects.ValueTo[string](output["path"]) != path || objects.ValueTo[int](output["count"]) != 2 {
		t.Fatalf("output = %#v", output)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "A A\n" || info.Mode().Perm() != 0o600 {
		t.Fatalf("body = %q mode = %o err = %v", body, info.Mode().Perm(), err)
	}
	output = performAction(t, action.FileEdit{}, map[string]*objects.Value{
		"path":       objects.NewValue(path),
		"oldString":  objects.NewValue("A A"),
		"newString":  objects.NewValue("one"),
		"replaceAll": objects.NewValue(false),
	})
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "one\n" || objects.ValueTo[int](output["count"]) != 1 {
		t.Fatalf("once = %q count = %d err = %v", body, objects.ValueTo[int](output["count"]), err)
	}
	output = performAction(t, action.FileEdit{}, map[string]*objects.Value{
		"path":      objects.NewValue(path),
		"oldString": objects.NewValue("one"),
		"newString": objects.NewValue(""),
	})
	body, err = os.ReadFile(path)
	if err != nil || string(body) != "\n" || objects.ValueTo[int](output["count"]) != 1 {
		t.Fatalf("deleted = %q err = %v", body, err)
	}
}

func TestFileEditRejectsBadReplacement(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := (action.FileEdit{}).Perform(context.Background(), map[string]*objects.Value{
		"path":      objects.NewValue(path),
		"oldString": objects.NewValue(""),
		"newString": objects.NewValue("x"),
	})
	if err == nil || !strings.Contains(err.Error(), `input "oldString" is required`) {
		t.Fatalf("empty: %v", err)
	}
	_, err = (action.FileEdit{}).Perform(context.Background(), map[string]*objects.Value{
		"path":      objects.NewValue(path),
		"oldString": objects.NewValue("keep"),
		"newString": objects.NewValue("keep"),
	})
	if err == nil || !strings.Contains(err.Error(), "identical") {
		t.Fatalf("identical: %v", err)
	}
	_, err = (action.FileEdit{}).Perform(context.Background(), map[string]*objects.Value{
		"path":      objects.NewValue(path),
		"oldString": objects.NewValue("missing"),
		"newString": objects.NewValue("x"),
	})
	if err == nil || !strings.Contains(err.Error(), "oldString not found") {
		t.Fatalf("missing text: %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil || string(body) != "keep" {
		t.Fatalf("body = %q err = %v", body, err)
	}
}

func TestFileReadCompilesAndRuns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("graph"), 0o644); err != nil {
		t.Fatal(err)
	}
	textField := ir.FieldDefinition{TypeDefinition: ir.TypeDefinition{Type: ir.TypeString}, Required: true}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "run",
		Exit:  "run",
		Contract: ir.ContractDefinition{
			Outputs: map[string]ir.FieldDefinition{"content": textField},
		},
		Nodes: []ir.NodeSpec{{
			Name: "run",
			Actor: &ir.ActorSpec{Id: "FileRead", Config: map[string]any{
				"path": path,
			}},
			Contract: &ir.ContractDefinition{
				Outputs: map[string]ir.FieldDefinition{"content": textField},
			},
		}},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var text, status string
	_ = compiled.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			text = objects.ValueTo[string](output["content"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted || text != "graph" {
		t.Fatalf("status=%q text=%q", status, text)
	}
}

func performAction(t *testing.T, node graph.Actor, input map[string]*objects.Value) map[string]*objects.Value {
	t.Helper()
	output, err := node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("perform: %v", err)
	}
	return output
}
