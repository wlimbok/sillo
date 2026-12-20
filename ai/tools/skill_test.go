package tools

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
)

func TestSkillToolWrapsRead(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lookup")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: lookup\ndescription: Look up\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := Skill{Roots: []string{root}}
	if got := tool.Prompt(); got != "Skills:\nlookup: Look up" {
		t.Fatalf("prompt: %q", got)
	}
	def := tool.Def()
	if def.Name != "skill" || def.Description == "" || def.InputSchema["type"] != "object" {
		t.Fatalf("def: %#v", def)
	}
	parts := tool.Call(context.Background(), `{"name":"lookup"}`)
	want := "Base directory for this skill: " + dir + "\n\nbody\n"
	if len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != want {
		t.Fatalf("call: %#v", parts)
	}
}

func TestSkillCallReportsFailureAsText(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lookup")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: lookup\ndescription: Look up\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tool := Skill{Roots: []string{root}}
	for name, input := range map[string]string{
		"unknown": `{"name":"missing"}`,
		"empty":   `{"name":""}`,
		"invalid": `{"name":`,
		"extra":   `{"name":"lookup"}{"name":"lookup"}`,
		"field":   `{"name":"lookup","body":"x"}`,
	} {
		t.Run(name, func(t *testing.T) {
			parts := tool.Call(context.Background(), input)
			if len(parts) != 1 || parts[0].Type != spec.TextMessage || len(parts[0].Content) < 7 || parts[0].Content[:7] != "error: " {
				t.Fatalf("parts: %#v", parts)
			}
		})
	}
	if parts := tool.Call(context.Background(), `{"name":"missing"}`); len(parts) != 1 || parts[0].Content != "error: skill not found" {
		t.Fatalf("unknown: %#v", parts)
	}
	if parts := tool.Call(context.Background(), `{"name":""}`); len(parts) != 1 || parts[0].Content != "error: name is required" {
		t.Fatalf("empty: %#v", parts)
	}
}
