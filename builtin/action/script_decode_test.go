package action

import (
	"strings"
	"testing"

	"github.com/wlimbok/sillo/internal/objects"
)

func TestDecodeScriptOutput(t *testing.T) {
	output, err := decodeScriptOutput([]byte("  {\"ok\":true,\"missing\":null}\n"))
	if err != nil {
		t.Fatalf("object: %v", err)
	}
	if !objects.ValueTo[bool](output["ok"]) {
		t.Fatalf("ok: %#v", output["ok"])
	}
	if output["missing"] == nil || !output["missing"].IsNil() {
		t.Fatalf("null field: %#v", output["missing"])
	}

	for _, stdout := range []string{`{"a":1}}`, `{"a":1}]`, `{"ok": true} }`, `{"a":1}{"b":2}`, `null`, ``} {
		if _, err := decodeScriptOutput([]byte(stdout)); err == nil || !strings.Contains(err.Error(), "script output must be a JSON object") {
			t.Fatalf("%q: %v", stdout, err)
		}
	}
}
