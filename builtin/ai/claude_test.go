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

func TestClaudeRejectsBlankTask(t *testing.T) {
	_, err := (ai.Claude{}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `input "task" is required`) {
		t.Fatalf("missing task: %v", err)
	}
	_, err = (ai.Claude{Task: "keep"}).Perform(context.Background(), map[string]*objects.Value{
		"task": objects.NewValue("  "),
	})
	if err == nil || !strings.Contains(err.Error(), `input "task" is required`) {
		t.Fatalf("blank override: %v", err)
	}
}

func TestClaudeRejectsContinueWithResume(t *testing.T) {
	_, err := (ai.Claude{Task: "do it", Resume: "sess", Continue: true}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "continue and resume are both set") {
		t.Fatalf("both: %v", err)
	}
}

func TestClaudeContinue(t *testing.T) {
	work := fakeClaude(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' plain\n")
	output, _, status, nodeErr := runClaudeGraph(t, ai.Claude{Task: "do it", Dir: work, Continue: true})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != "plain" {
		t.Fatalf("status=%s err=%s output=%#v", status, nodeErr, output)
	}
	args, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "-p\ndo it\n--continue\n" {
		t.Fatalf("args = %q", args)
	}
}

func TestClaudeRejectsOutputFormat(t *testing.T) {
	_, err := (ai.Claude{Task: "do it", OutputFormat: "yaml"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "outputFormat must be text, json, or stream-json") {
		t.Fatalf("bad format: %v", err)
	}
	_, err = (ai.Claude{Task: "do it", IncludePartialMessages: true}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "includePartialMessages requires outputFormat stream-json") {
		t.Fatalf("partial without stream: %v", err)
	}
}

func TestClaudeStreamsLinesAndReturnsTaskResult(t *testing.T) {
	work := fakeClaude(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' '{\"type\":\"assistant\"}'\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"done\",\"session_id\":\"s1\",\"is_error\":false}'\n")
	output, lines, status, _ := runClaudeGraph(t, ai.Claude{
		Task:                   "do it",
		Dir:                    work,
		OutputFormat:           "stream-json",
		IncludePartialMessages: true,
		AllowedTools:           []string{"Read", " ", "Edit"},
		PermissionMode:         "acceptEdits",
		Resume:                 "sess",
		EventName:              "trace",
	})
	resultLine := `{"type":"result","result":"done","session_id":"s1","is_error":false}`
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != resultLine || objects.ValueTo[string](output["sessionId"]) != "s1" {
		t.Fatalf("output = %#v", output)
	}
	if strings.Join(lines, "\n") != "{\"type\":\"assistant\"}\n{\"type\":\"result\",\"result\":\"done\",\"session_id\":\"s1\",\"is_error\":false}" {
		t.Fatalf("events = %#v", lines)
	}
	args, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimRight(string(args), "\n"), "\n")
	want := []string{"-p", "do it", "--output-format", "stream-json", "--verbose", "--include-partial-messages", "--allowedTools", "Read,Edit", "--permission-mode", "acceptEdits", "--resume", "sess"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("args = %#v", got)
	}
}

func TestClaudeTextModeOmitsStreamFlags(t *testing.T) {
	work := fakeClaude(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' plain\n")
	output, lines, status, _ := runClaudeGraph(t, ai.Claude{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != "plain" || objects.ValueTo[string](output["sessionId"]) != "" || len(lines) != 0 {
		t.Fatalf("output = %#v events = %#v", output, lines)
	}
	args, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(args) != "-p\ndo it\n" {
		t.Fatalf("args = %q", args)
	}
}

func TestClaudeTaskFailure(t *testing.T) {
	work := fakeClaude(t, "#!/bin/sh\necho warn >&2\nexit 4\n")
	_, _, status, nodeErr := runClaudeGraph(t, ai.Claude{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "warn") {
		t.Fatalf("text failure: status=%s err=%s", status, nodeErr)
	}
	work = fakeClaude(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"result\",\"result\":\"no auth\",\"is_error\":true}'\n")
	_, _, status, nodeErr = runClaudeGraph(t, ai.Claude{Task: "do it", Dir: work, OutputFormat: "stream-json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "no auth") {
		t.Fatalf("task failure: status=%s err=%s", status, nodeErr)
	}
}

func TestClaudeMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := (ai.Claude{Task: "do it"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "claude not found") {
		t.Fatalf("missing binary: %v", err)
	}
}

func TestClaudeCompiles(t *testing.T) {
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
			Actor: &ir.ActorSpec{Id: "Claude", Config: map[string]any{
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

func fakeClaude(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return t.TempDir()
}

func runClaudeGraph(t *testing.T, node ai.Claude) (map[string]*objects.Value, []string, string, string) {
	t.Helper()
	g, err := (&graph.Builder{}).
		AddActor("run", node, nil).
		SetEntry("run", nil).
		SetExit("run", nil).
		Build("claude-test")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var output map[string]*objects.Value
	var status, nodeErr string
	var lines []string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.CustomEvent+"trace" {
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
