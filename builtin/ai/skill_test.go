package ai

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestSkillNodeLoadsNamedSkill(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "lookup")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: lookup\ndescription: Look up\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := localParts(t, Skill{Roots: []string{root}}, `{"name":"lookup"}`)
	if !strings.Contains(got, "Base directory for this skill: "+dir) || !strings.Contains(got, "body") {
		t.Fatalf("load: %s", got)
	}
	cleared := localParts(t, Skill{Roots: []string{root}}, `{"name":"lookup"}`, map[string]*objects.Value{
		"roots": objects.NewValue([]string{}),
	})
	if !strings.Contains(cleared, "skill not found") {
		t.Fatalf("input roots: %s", cleared)
	}
	definition := runToolDefinition(t, "skill", SkillToolDef{})
	if definition.Name != "skill" || strings.Contains(definition.Description, "Look up") {
		t.Fatalf("definition: %#v", definition)
	}
	promptOut, err := (SkillCatalog{Roots: []string{root}}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](promptOut["catalog"]); !strings.Contains(got, "lookup: Look up") {
		t.Fatalf("catalog: %s", got)
	}
	clearedPrompt, err := (SkillCatalog{Roots: []string{root}}).Perform(context.Background(), map[string]*objects.Value{
		"roots": objects.NewValue([]string{}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := objects.ValueTo[string](clearedPrompt["catalog"]); got != "" {
		t.Fatalf("cleared catalog: %q", got)
	}
}
