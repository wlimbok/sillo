package skill

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSkillReadsDirectories(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "lookup", "---\nname: lookup\ndescription: \"Look up a record\"\norigin: custom\n---\n\n# Lookup\n\nUse scripts/run.sh.\n")
	writeSkill(t, root, "plain", "---\nname: plain\ndescription: Only a name\n---\nbody\n")
	writeSkill(t, root, "quoted", "---\nname: quoted\ndescription: \"Keep quotes\"\n---\nbody\n")
	writeSkill(t, root, "renamed", "---\nname: other\ndescription: name differs from the directory\n---\nno\n")
	writeSkill(t, root, "blank", "---\nname: blank\ndescription:\n---\nno\n")
	writeSkill(t, root, "broken", "no frontmatter\n")
	writeSkill(t, root, "empty", "---\n---\nbody\n")
	if err := os.WriteFile(filepath.Join(root, "note.txt"), []byte("not a skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := t.TempDir()
	writeSkill(t, later, "lookup", "---\nname: lookup\ndescription: Later text\n---\nnew\n")

	loaded := Reader{Roots: []string{"", root, filepath.Join(root, "missing"), later}}
	want := "Skills:\nlookup: Later text\nplain: Only a name\nquoted: \"Keep quotes\"\nrenamed: name differs from the directory"
	if got := loaded.Catalog(); got != want {
		t.Fatalf("catalog: %q", got)
	}
	text, err := loaded.Read("lookup")
	wantBody := "Base directory for this skill: " + filepath.Join(later, "lookup") + "\n\nnew\n"
	if err != nil || text != wantBody {
		t.Fatalf("read: %v %q", err, text)
	}
	text, err = loaded.Read("plain")
	if err != nil || text != "Base directory for this skill: "+filepath.Join(root, "plain")+"\n\nbody\n" {
		t.Fatalf("plain: %v %q", err, text)
	}
	text, err = loaded.Read("renamed")
	if err != nil || text != "Base directory for this skill: "+filepath.Join(root, "renamed")+"\n\nno\n" {
		t.Fatalf("directory name: %v %q", err, text)
	}
	if _, err = loaded.Read("blank"); err == nil || err.Error() != "skill not found" {
		t.Fatalf("empty description: %v", err)
	}
	if strings.Contains(loaded.Catalog(), "empty") {
		t.Fatal("empty frontmatter was catalogued")
	}
	if _, err = loaded.Read("empty"); err == nil || err.Error() != "skill not found" {
		t.Fatalf("empty frontmatter: %v", err)
	}
	outside := t.TempDir()
	writeSkill(t, outside, "hidden", "---\nname: hidden\ndescription: Hidden\n---\nhidden\n")
	if err := os.Symlink(filepath.Join(outside, "hidden"), filepath.Join(root, "hidden")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(loaded.Catalog(), "hidden: Hidden") {
		t.Fatal("catalog skipped a readable symlink")
	}
	text, err = loaded.Read("hidden")
	if err != nil || !strings.Contains(text, "hidden") {
		t.Fatalf("symlink: %v %q", err, text)
	}
	if _, err = loaded.Read("../hidden"); err == nil || err.Error() != "skill not found" {
		t.Fatalf("path name: %v", err)
	}
	if (Reader{}).Catalog() != "" {
		t.Fatal("missing roots returned a catalog")
	}
	if (Reader{Roots: []string{"", "  "}}).Catalog() != "" {
		t.Fatal("blank roots returned a catalog")
	}
	onlyBlank := t.TempDir()
	writeSkill(t, onlyBlank, "blank", "---\nname: blank\ndescription:\n---\nno\n")
	if got := (Reader{Roots: []string{onlyBlank}}).Catalog(); got != "" {
		t.Fatalf("empty descriptions: %q", got)
	}
}

func TestSkillFrontmatterIgnoresBlankLinesAndCRLF(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "crlf", "---\r\nname: crlf\r\ndescription: Windows\r\n---\r\nbody\r\n")
	writeSkill(t, root, "lead", "\n\n---\nname: lead\ndescription: After blanks\n---\nbody\n")
	writeSkill(t, root, "gap", "---\n\ndescription: Gap\n\n---\nbody\n")
	loaded := Reader{Roots: []string{root}}
	got := loaded.Catalog()
	for _, want := range []string{"crlf: Windows", "lead: After blanks", "gap: Gap"} {
		if !strings.Contains(got, want) {
			t.Fatalf("catalog %q missing %q", got, want)
		}
	}
	text, err := loaded.Read("crlf")
	if err != nil || !strings.Contains(text, "body") || strings.Contains(text, "description:") {
		t.Fatalf("crlf read: %v %q", err, text)
	}
	text, err = loaded.Read("lead")
	if err != nil || !strings.HasSuffix(text, "\nbody\n") {
		t.Fatalf("lead read: %v %q", err, text)
	}
}

func writeSkill(t *testing.T, root, name, content string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
