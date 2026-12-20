package local

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditFileRejectsEmptyOrIdenticalOld(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "note.txt")
	if err := os.WriteFile(path, []byte("a"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := EditFile(path, "", "x", true); err == nil {
		t.Fatal("empty old was accepted")
	}
	if _, err := EditFile(path, "a", "a", false); err == nil {
		t.Fatal("identical old and new was accepted")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "a" {
		t.Fatalf("file changed: %q", data)
	}
}
