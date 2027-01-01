package ai_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/builtin/ai"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/ir"
	"github.com/wlimbok/sillo/objects"
)

func TestCodexRejectsBlankTask(t *testing.T) {
	_, err := (ai.Codex{}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `input "task" is required`) {
		t.Fatalf("missing task: %v", err)
	}
}

func TestCodexRejectsBothResumeForms(t *testing.T) {
	_, err := (ai.Codex{Task: "do it", Resume: "sess", ResumeLast: true}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "resume and resumeLast are both set") {
		t.Fatalf("both resume forms: %v", err)
	}
}

func TestCodexJSONReturnsLastAnswer(t *testing.T) {
	answer := `{"type":"item.completed","item":{"type":"agent_message","text":"done"}}`
	work := fakeCodex(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' '{\"type\":\"thread.started\",\"thread_id\":\"thr_1\"}'\nprintf '%s\\n' '"+answer+"'\n")
	output, lines, status, nodeErr := runCodexGraph(t, ai.Codex{
		Task:             "do it",
		Dir:              work,
		JSON:             true,
		Sandbox:          "workspace-write",
		ApproveForMe:     true,
		SkipGitRepoCheck: true,
		Ephemeral:        true,
		Resume:           "sess",
		EventName:        "trace",
	})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != answer || objects.ValueTo[string](output["sessionId"]) != "thr_1" {
		t.Fatalf("status=%s err=%s output=%#v", status, nodeErr, output)
	}
	if strings.Join(lines, "\n") != "{\"type\":\"thread.started\",\"thread_id\":\"thr_1\"}\n"+answer {
		t.Fatalf("events = %#v", lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{"exec", "--json", "--sandbox", "workspace-write", "--approve-for-me", "--skip-git-repo-check", "--ephemeral", "-C", work, "resume", "sess", "do it"}, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("args = %q", got)
	}
}

func TestCodexTextModeOmitsJSON(t *testing.T) {
	work := fakeCodex(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' plain\n")
	output, lines, status, nodeErr := runCodexGraph(t, ai.Codex{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != "plain" || objects.ValueTo[string](output["sessionId"]) != "" || len(lines) != 0 {
		t.Fatalf("status=%s err=%s output=%#v events=%#v", status, nodeErr, output, lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "exec\n-C\n"+work+"\ndo it\n" {
		t.Fatalf("args = %q", got)
	}
}

func TestCodexTaskFailure(t *testing.T) {
	work := fakeCodex(t, "#!/bin/sh\necho warn >&2\nexit 4\n")
	_, _, status, nodeErr := runCodexGraph(t, ai.Codex{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "warn") {
		t.Fatalf("text failure: status=%s err=%s", status, nodeErr)
	}
	work = fakeCodex(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"turn.failed\",\"error\":{\"message\":\"no auth\"}}'\n")
	_, _, status, nodeErr = runCodexGraph(t, ai.Codex{Task: "do it", Dir: work, JSON: true})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "no auth") {
		t.Fatalf("task failure: status=%s err=%s", status, nodeErr)
	}
}

func TestCodexMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := (ai.Codex{Task: "do it"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "codex not found") {
		t.Fatalf("missing binary: %v", err)
	}
}

func TestCodexCompiles(t *testing.T) {
	textField := ir.FieldDefinition{TypeDefinition: ir.TypeDefinition{Type: ir.TypeString}, Required: true}
	outputs := map[string]ir.FieldDefinition{
		"result":    textField,
		"sessionId": textField,
	}
	_, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry: "run",
		Exit:  "run",
		Contract: ir.ContractDefinition{
			Outputs: outputs,
		},
		Nodes: []ir.NodeSpec{{
			Name: "run",
			Actor: &ir.ActorSpec{Id: "Codex", Config: map[string]any{
				"task": "do it",
			}},
			Contract: &ir.ContractDefinition{
				Outputs: outputs,
			},
		}},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
}

func fakeCodex(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return t.TempDir()
}

func runCodexGraph(t *testing.T, node ai.Codex) (map[string]*objects.Value, []string, string, string) {
	t.Helper()
	g, err := (&graph.Builder{}).
		AddActor("run", node, nil).
		SetEntry("run", nil).
		SetExit("run", nil).
		Build("codex-test")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var output map[string]*objects.Value
	var status, nodeErr string
	var lines []string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.CustomEvent+"trace" || event.Name == graph.CustomEvent+"codex" {
			lines = append(lines, objects.ValueTo[string](event.Data["line"]))
		}
		if event.Name == graph.NodeErrEvent {
			for _, value := range event.Data {
				failure := objects.ValueTo[map[string]*objects.Value](value)
				nodeErr = objects.ValueTo[string](failure["message"])
			}
		}
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]*objects.Value](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Fatalf("range: %v", err)
	}
	return output, lines, status, nodeErr
}
