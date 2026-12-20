package action_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/builtin/action"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/ir"
)

func TestBashReturnsStdoutAndStderr(t *testing.T) {
	output := performBash(t, action.Bash{Command: "echo hi; echo warn >&2"}, nil)
	if objects.ValueTo[string](output["stdout"]) != "hi\n" || objects.ValueTo[string](output["stderr"]) != "warn\n" || objects.ValueTo[int](output["code"]) != 0 {
		t.Fatalf("output = %#v", output)
	}
}

func TestBashInputOverridesCommand(t *testing.T) {
	output := performBash(t, action.Bash{Command: "echo from-node"}, map[string]*objects.Value{
		"command": objects.NewValue("printf wired"),
	})
	if objects.ValueTo[string](output["stdout"]) != "wired" || objects.ValueTo[string](output["stderr"]) != "" {
		t.Fatalf("stdout = %#v stderr = %#v", output["stdout"], output["stderr"])
	}
}

func TestBashRejectsBlankCommand(t *testing.T) {
	_, err := (action.Bash{}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `input "command" is required`) {
		t.Fatalf("missing command: %v", err)
	}
	_, err = (action.Bash{Command: "echo kept"}).Perform(context.Background(), map[string]*objects.Value{
		"command": objects.NewValue("  "),
	})
	if err == nil || !strings.Contains(err.Error(), `input "command" is required`) {
		t.Fatalf("blank override: %v", err)
	}
}

func TestBashReturnsNonZeroExit(t *testing.T) {
	output := performBash(t, action.Bash{Command: "echo boom >&2; exit 2"}, nil)
	if objects.ValueTo[string](output["stderr"]) != "boom\n" || objects.ValueTo[int](output["code"]) != 2 {
		t.Fatalf("output = %#v", output)
	}
}

func TestBashCompilesAndRuns(t *testing.T) {
	textField := ir.FieldDefinition{TypeDefinition: ir.TypeDefinition{Type: ir.TypeString}, Required: true}
	outputs := map[string]ir.FieldDefinition{"stdout": textField, "stderr": textField}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "run",
		Exit:  "run",
		Contract: ir.ContractDefinition{
			Outputs: outputs,
		},
		Nodes: []ir.NodeSpec{{
			Name: "run",
			Actor: &ir.ActorSpec{Id: "Bash", Config: map[string]any{
				"command": "printf graph",
			}},
			Contract: &ir.ContractDefinition{
				Outputs: outputs,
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
			text = objects.ValueTo[string](output["stdout"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted || text != "graph" {
		t.Fatalf("status=%q text=%q", status, text)
	}
}

func performBash(t *testing.T, node action.Bash, input map[string]*objects.Value) map[string]*objects.Value {
	t.Helper()
	output, err := node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("perform: %v", err)
	}
	return output
}

func TestBashUsesDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	output := performBash(t, action.Bash{}, map[string]*objects.Value{
		"command": objects.NewValue("cat note.txt"),
		"dir":     objects.NewValue(dir),
	})
	if objects.ValueTo[string](output["stdout"]) != "inside" || objects.ValueTo[int](output["code"]) != 0 {
		t.Fatalf("output = %#v", output)
	}
	file := filepath.Join(dir, "note.txt")
	_, err := (action.Bash{Command: "pwd", Dir: file}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "dir is not a directory") {
		t.Fatalf("file dir: %v", err)
	}
}
