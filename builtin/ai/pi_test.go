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

func TestPiRejectsBlankTask(t *testing.T) {
	_, err := (ai.Pi{}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), `input "task" is required`) {
		t.Fatalf("missing task: %v", err)
	}
}

func TestPiRejectsSessionConflicts(t *testing.T) {
	_, err := (ai.Pi{Task: "do it", Continue: true, Session: "ses_1"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "cannot be combined") {
		t.Fatalf("continue and session: %v", err)
	}
	_, err = (ai.Pi{Task: "do it", Provider: "anthropic"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "provider requires model") {
		t.Fatalf("provider without model: %v", err)
	}
	_, err = (ai.Pi{Task: "do it", Mode: "rpc"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "mode must be text or json") {
		t.Fatalf("rpc: %v", err)
	}
}

func TestPiJSONReturnsLastAssistantMessage(t *testing.T) {
	header := `{"type":"session","id":"ses_1"}`
	user := `{"type":"message_end","message":{"role":"user","content":"do it"}}`
	answer := `{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`
	events := []string{header, user, answer}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\n"
	for _, line := range events {
		script += "printf '%s\\n' '" + line + "'\n"
	}
	work := fakePi(t, script)
	output, lines, status, nodeErr := runPiGraph(t, ai.Pi{
		Task:               "do it",
		Dir:                work,
		Mode:               "json",
		Model:              "sonnet:high",
		Provider:           "anthropic",
		Thinking:           "high",
		Session:            "ses_1",
		Tools:              "read,bash",
		AppendSystemPrompt: []string{"be brief", " "},
		File:               []string{"a.go", "@b.go"},
		EventName:          "trace",
	})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != answer || objects.ValueTo[string](output["sessionId"]) != "ses_1" {
		t.Fatalf("status=%s err=%s output=%#v", status, nodeErr, output)
	}
	if strings.Join(lines, "\n") != strings.Join(events, "\n") {
		t.Fatalf("events = %#v", lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join([]string{"--mode", "json", "--model", "sonnet:high", "--provider", "anthropic", "--thinking", "high", "--session", "ses_1", "--tools", "read,bash", "--append-system-prompt", "be brief", "@a.go", "@b.go", "--", "do it"}, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("args = %q", got)
	}
}

func TestPiTextUsesPrint(t *testing.T) {
	work := fakePi(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > args\nprintf '%s\\n' plain\n")
	output, lines, status, nodeErr := runPiGraph(t, ai.Pi{Task: "do it", Dir: work, NoSession: true})
	if status != graph.RuntimeStatusCompleted || objects.ValueTo[string](output["result"]) != "plain" || objects.ValueTo[string](output["sessionId"]) != "" || len(lines) != 0 {
		t.Fatalf("status=%s err=%s output=%#v events=%#v", status, nodeErr, output, lines)
	}
	got, err := os.ReadFile(filepath.Join(work, "args"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "-p\n--no-session\n--\ndo it\n" {
		t.Fatalf("args = %q", got)
	}
}

func TestPiTaskFailure(t *testing.T) {
	work := fakePi(t, "#!/bin/sh\necho warn >&2\nexit 4\n")
	_, _, status, nodeErr := runPiGraph(t, ai.Pi{Task: "do it", Dir: work})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "warn") {
		t.Fatalf("text failure: status=%s err=%s", status, nodeErr)
	}
	work = fakePi(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"error\",\"error\":\"no auth\"}'\n")
	_, _, status, nodeErr = runPiGraph(t, ai.Pi{Task: "do it", Dir: work, Mode: "json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "no auth") {
		t.Fatalf("task failure: status=%s err=%s", status, nodeErr)
	}
	work = fakePi(t, "#!/bin/sh\nprintf '%s\\n' '{\"type\":\"session\",\"id\":\"ses_1\"}'\n")
	_, _, status, nodeErr = runPiGraph(t, ai.Pi{Task: "do it", Dir: work, Mode: "json"})
	if status != graph.RuntimeStatusNodeFailed || !strings.Contains(nodeErr, "pi result is missing") {
		t.Fatalf("missing message: status=%s err=%s", status, nodeErr)
	}
}

func TestPiMissingBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := (ai.Pi{Task: "do it"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "pi not found") {
		t.Fatalf("missing binary: %v", err)
	}
}

func TestPiCompiles(t *testing.T) {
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
			Actor: &ir.ActorSpec{Id: "Pi", Config: map[string]any{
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

func fakePi(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pi"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return t.TempDir()
}

func runPiGraph(t *testing.T, node ai.Pi) (map[string]*objects.Value, []string, string, string) {
	t.Helper()
	g, err := (&graph.Builder{}).
		AddActor("run", node, nil).
		SetEntry("run", nil).
		SetExit("run", nil).
		Build("pi-test")
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var output map[string]*objects.Value
	var status, nodeErr string
	var lines []string
	if err := g.Launch(graph.Config{}).Range(func(event graph.Event) {
		if event.Name == graph.CustomEvent+"trace" || event.Name == graph.CustomEvent+"pi" {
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
