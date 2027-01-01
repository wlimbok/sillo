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

func TestOpenCodeRejectsBlankTask(t *testing.T) {
	_, err := (ai.OpenCode{}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `input "task" is required`) {
		t.Fatalf("missing task: %v", err)
	}
}

func TestOpenCodeRejectsSessionConflicts(t *testing.T) {
	_, err := (ai.OpenCode{Task: "do it", Continue: true, Session: "ses_1"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "continue and session are both set") {
		t.Fatalf("both session forms: %v", err)
	}
	_, err = (ai.OpenCode{Task: "do it", Fork: true}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "fork requires continue or session") {
		t.Fatalf("fork alone: %v", err)
	}
	_, err = (ai.OpenCode{Task: "do it", Worktree: true, Continue: true}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "worktree cannot be combined with continue or session") {
		t.Fatalf("worktree and continue: %v", err)
	}
}

func TestOpenCodeJSONJoinsTextAfterLastTool(t *testing.T) {
	events := []string{
		`{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"looking "}}`,
		`{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool"}}`,
		`{"type":"reasoning","sessionID":"ses_1","part":{"type":"reasoning","text":"secret"}}`,
		`{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"do"}}`,
		`{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"ne"}}`,
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\n"
	for _, line := range events {
		script += "printf '%s\\n' '" + line + "'\n"
	}
	work := fakeOpenCode(t, script)
	output, lines, status, nodeErr := runOpenCodeGraph(t, ai.OpenCode{
		Task:      "do it",
		Dir:       work,
		Format:    "json",
		Model:     "anthropic/claude-sonnet-5-5",
		Agent:     "build",
		Session:   "ses_1",
		Fork:      true,
		File:      []string{"a.go", " ", "b.go"},
		Title:     "review",
		Archived:  true,
		Thinking:  true,
		Auto:      true,
		EventName: "trace",
	})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != `{"type":"text","sessionID":"ses_1","text":"done"}` || objects.ValueTo[string](output["sessionId"]) != "ses_1" {
		t.Fatalf("status=%s err=%s output=%#v", status, nodeErr, output)
	}
	if strings.Join(lines, "\n") != strings.Join(events, "\n") {
		t.Fatalf("events = %#v", lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{"run", "--format", "json", "--model", "anthropic/claude-sonnet-5-5", "--agent", "build", "--session", "ses_1", "--fork", "--auto", "--archived", "--thinking", "--title", "review", "--file", "a.go", "--file", "b.go", "do it"}, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("args = %q", got)
	}
}

func TestOpenCodeDefaultOmitsFormat(t *testing.T) {
	work := fakeOpenCode(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' plain\n")
	output, lines, status, nodeErr := runOpenCodeGraph(t, ai.OpenCode{Task: "do it", Dir: work, Worktree: true, WorktreeName: "feat"})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != "plain" || objects.ValueTo[string](output["sessionId"]) != "" || len(lines) != 0 {
		t.Fatalf("status=%s err=%s output=%#v events=%#v", status, nodeErr, output, lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "run\n--worktree=feat\ndo it\n" {
		t.Fatalf("args = %q", got)
	}
}

func TestOpenCodeTaskFailure(t *testing.T) {
	work := fakeOpenCode(t, "#!/bin/sh\necho warn >&2\nexit 4\n")
	_, _, status, nodeErr := runOpenCodeGraph(t, ai.OpenCode{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "warn") {
		t.Fatalf("text failure: status=%s err=%s", status, nodeErr)
	}
	work = fakeOpenCode(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"error\",\"sessionID\":\"ses_1\",\"error\":{\"message\":\"no auth\"}}'\n")
	_, _, status, nodeErr = runOpenCodeGraph(t, ai.OpenCode{Task: "do it", Dir: work, Format: "json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "no auth") {
		t.Fatalf("task failure: status=%s err=%s", status, nodeErr)
	}
	work = fakeOpenCode(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"step_start\",\"sessionID\":\"ses_1\"}'\n")
	_, _, status, nodeErr = runOpenCodeGraph(t, ai.OpenCode{Task: "do it", Dir: work, Format: "json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "opencode result is missing") {
		t.Fatalf("missing text: status=%s err=%s", status, nodeErr)
	}
	work = fakeOpenCode(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"text\",\"sessionID\":\"ses_1\",\"part\":{\"text\":\"looking\"}}'\nprintf '%s\\n' '{\"type\":\"tool_use\",\"sessionID\":\"ses_1\"}'\n")
	_, _, status, nodeErr = runOpenCodeGraph(t, ai.OpenCode{Task: "do it", Dir: work, Format: "json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "opencode result is missing") {
		t.Fatalf("text before tool: status=%s err=%s", status, nodeErr)
	}
}

func TestOpenCodeMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := (ai.OpenCode{Task: "do it"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "opencode not found") {
		t.Fatalf("missing binary: %v", err)
	}
}

func TestOpenCodeCompiles(t *testing.T) {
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
			Actor: &ir.ActorSpec{Id: "OpenCode", Config: map[string]any{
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

func fakeOpenCode(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return t.TempDir()
}

func runOpenCodeGraph(t *testing.T, node ai.OpenCode) (map[string]*objects.Value, []string, string, string) {
	t.Helper()
	g, err := (&graph.Builder{}).
		AddActor("run", node, nil).
		SetEntry("run", nil).
		SetExit("run", nil).
		Build("opencode-test")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var output map[string]*objects.Value
	var status, nodeErr string
	var lines []string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.CustomEvent+"trace" || event.Name == graph.CustomEvent+"opencode" {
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
