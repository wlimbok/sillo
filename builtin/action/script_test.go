package action_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wlimbok/sillo/builtin/action"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/ir"
)

const pythonSum = `
import json, sys
data = json.load(sys.stdin)
print("log", file=sys.stderr)
json.dump({"sum": data["left"] + data["right"], "keys": sorted(data)}, sys.stdout)
`

const javascriptSum = `
let raw = "";
process.stdin.setEncoding("utf8");
process.stdin.on("data", (chunk) => { raw += chunk; });
process.stdin.on("end", () => {
  const data = JSON.parse(raw);
  process.stdout.write(JSON.stringify({sum: data.left + data.right, keys: Object.keys(data).sort()}));
});
`

func TestScriptPythonAndJavaScript(t *testing.T) {
	input := map[string]*objects.Value{
		"left":  objects.NewValue(1),
		"right": objects.NewValue(2),
	}
	for _, test := range []struct {
		name     string
		language string
		source   string
	}{
		{name: "python", language: "python", source: pythonSum},
		{name: "javascript", language: "javascript", source: javascriptSum},
	} {
		t.Run(test.name, func(t *testing.T) {
			output := performScript(t, action.Script{Language: test.language, Source: test.source}, input)
			if got := objects.ValueTo[float64](output["sum"]); got != 3 {
				t.Fatalf("sum = %v", got)
			}
			keys := objects.ValueTo[[]any](output["keys"])
			if len(keys) != 2 || keys[0] != "left" || keys[1] != "right" {
				t.Fatalf("keys = %#v", keys)
			}
		})
	}
}

func TestScriptInputIsTheWholePayload(t *testing.T) {
	source := `import json, sys
data = json.load(sys.stdin)
json.dump({"language": data["language"], "source": data["source"]}, sys.stdout)
`
	output := performScript(t, action.Script{Language: "python", Source: source}, map[string]*objects.Value{
		"language": objects.NewValue("not-the-interpreter"),
		"source":   objects.NewValue("not-the-program"),
	})
	if objects.ValueTo[string](output["language"]) != "not-the-interpreter" || objects.ValueTo[string](output["source"]) != "not-the-program" {
		t.Fatalf("input was not passed through: %#v", output)
	}
}

func TestScriptRejectsLanguageAndSource(t *testing.T) {
	for _, test := range []struct {
		name  string
		node  action.Script
		input map[string]*objects.Value
		want  string
	}{
		{name: "missing language", want: `config "language" is required`},
		{name: "blank language", node: action.Script{Language: "  ", Source: "x"}, want: `config "language" is required`},
		{name: "unsupported language", node: action.Script{Language: "ruby", Source: "x"}, want: `unsupported language "ruby"`},
		{name: "missing source", node: action.Script{Language: "python"}, want: `config "source" is required`},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := test.node.Perform(context.Background(), test.input)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v", err)
			}
		})
	}
}

func TestScriptFailureAndIllegalOutput(t *testing.T) {
	_, err := (action.Script{Language: "python", Source: "import sys\nsys.stderr.write('boom\\n')\nraise SystemExit(2)\n"}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "script exited 2") || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("exit: %v", err)
	}
	for _, source := range []string{
		"import sys\nsys.stdout.write('[1]')\n",
		"import sys\nsys.stdout.write('nope')\n",
		"import sys\nsys.stdout.write('{\"a\": 1}{\"b\": 2}')\n",
	} {
		_, err := (action.Script{Language: "python", Source: source}).Perform(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "JSON object") {
			t.Fatalf("source %q: %v", source, err)
		}
	}
}

func TestScriptCancelStopsChildProcess(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "pid")
	source := `
import json, sys, subprocess, time
data = json.load(sys.stdin)
proc = subprocess.Popen(["sleep", "60"])
with open(data["ready"], "w") as handle:
    handle.write(str(proc.pid))
time.sleep(60)
`
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		_, err := (action.Script{Language: "python", Source: source}).Perform(ctx, map[string]*objects.Value{
			"ready": objects.NewValue(ready),
		})
		errCh <- err
	}()
	pid := waitChildPID(t, ready)
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancel result: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not return")
	}
	waitProcessGone(t, pid)
}

func TestScriptMissingInterpreterAndStartFailure(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := (action.Script{Language: "python", Source: "print(1)\n"}).Perform(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), `interpreter "python3" not found`) {
			t.Fatalf("missing: %v", err)
		}
	})
	t.Run("start", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "python3"), []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", dir)
		_, err := (action.Script{Language: "python", Source: "print(1)\n"}).Perform(context.Background(), nil)
		if err == nil || !strings.Contains(err.Error(), "start script") {
			t.Fatalf("start: %v", err)
		}
		if errors.Is(err, exec.ErrNotFound) {
			t.Fatalf("start reported as missing interpreter: %v", err)
		}
	})
}

func TestScriptCompilesAndRuns(t *testing.T) {
	number := func(name string) ir.FieldDefinition {
		return ir.FieldDefinition{TypeDefinition: ir.TypeDefinition{Type: ir.TypeNumber}, Required: true}
	}
	fields := ir.ContractDefinition{
		Inputs:  map[string]ir.FieldDefinition{"left": number("left"), "right": number("right")},
		Outputs: map[string]ir.FieldDefinition{"sum": number("sum")},
	}
	compiled, err := ir.NewBuiltin().Compile(ir.Spec{
		Entry:    "run",
		Exit:     "run",
		Contract: fields,
		Nodes: []ir.NodeSpec{{
			Name: "run",
			Actor: &ir.ActorSpec{Id: "Script", Config: map[string]any{
				"language": "python",
				"source":   pythonSum,
			}},
			Contract: &fields,
		}},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var sum float64
	var status string
	_ = compiled.Launch(graph.Config{Input: map[string]*objects.Value{
		"left":  objects.NewValue(1),
		"right": objects.NewValue(2),
	}}).Range(func(event graph.Event) {
		if event.Name == graph.EndEvent {
			output := objects.ValueTo[map[string]*objects.Value](event.Data["output"])
			sum = objects.ValueTo[float64](output["sum"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	})
	if status != graph.RuntimeStatusCompleted || sum != 3 {
		t.Fatalf("status=%q sum=%v", status, sum)
	}

	_, err = ir.NewBuiltin().Compile(ir.Spec{
		Entry: "run",
		Exit:  "run",
		Nodes: []ir.NodeSpec{{
			Name:  "run",
			Actor: &ir.ActorSpec{Id: "Script", Config: map[string]any{"language": "python", "source": "x", "extra": true}},
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "unknown") {
		t.Fatalf("unknown config: %v", err)
	}
}

func performScript(t *testing.T, node action.Script, input map[string]*objects.Value) map[string]*objects.Value {
	t.Helper()
	output, err := node.Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("perform: %v", err)
	}
	return output
}

func waitChildPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(path)
		if err == nil {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(body)))
			if convErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("script did not write the child pid")
	return 0
}

func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("child %d still running", pid)
}

func TestScriptUsesConfiguredDirAndPassesDirInput(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("inside"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import json, sys
data = json.load(sys.stdin)
json.dump({"text": open("note.txt").read(), "dir": data["dir"]}, sys.stdout)
`
	output := performScript(t, action.Script{Language: "python", Source: source, Dir: dir}, map[string]*objects.Value{
		"dir": objects.NewValue("from-input"),
	})
	if objects.ValueTo[string](output["text"]) != "inside" || objects.ValueTo[string](output["dir"]) != "from-input" {
		t.Fatalf("output = %#v", output)
	}
	_, err := (action.Script{Language: "python", Source: "print('{}')", Dir: filepath.Join(dir, "note.txt")}).Perform(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "dir is not a directory") {
		t.Fatalf("file dir: %v", err)
	}
}
