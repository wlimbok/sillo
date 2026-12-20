package example

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/ir"
	"github.com/wlimbok/sillo/storer"
)

type irChallengeRunResult struct {
	output map[string]any
	status string
	reason string
	errors []any
}

func TestChallengeIRFixturesRun(t *testing.T) {
	t.Run("fibonacci", func(t *testing.T) {
		compiled := compileChallengeFixture(t, "fibonacci.ir.json")
		cases := map[int]float64{
			0:  0,
			1:  1,
			10: 55,
		}
		for input, want := range cases {
			result := runIRChallengeGraph(t, compiled, graph.Config{Input: map[string]*objects.Value{"n": objects.NewValue(input)}})
			requireIRChallengeCompleted(t, result)
			if got := result.output["result"]; !sameIRChallengeNumber(got, want) {
				t.Fatalf("unexpected fibonacci result for %d: %#v", input, got)
			}
		}
	})

	t.Run("quicksort", func(t *testing.T) {
		compiled := compileChallengeFixture(t, "quicksort.ir.json")
		cases := []struct {
			input []any
			want  []float64
		}{
			{input: []any{3, 1, 2}, want: []float64{1, 2, 3}},
			{input: []any{}, want: []float64{}},
			{input: []any{5, -1, 5, 0}, want: []float64{-1, 0, 5, 5}},
		}
		for _, tt := range cases {
			result := runIRChallengeGraph(t, compiled, graph.Config{Input: map[string]*objects.Value{"values": objects.NewValue(tt.input)}})
			requireIRChallengeCompleted(t, result)
			if got := result.output["result"]; !sameIRChallengeNumberArray(got, tt.want) {
				t.Fatalf("unexpected quicksort result for %#v: %#v", tt.input, got)
			}
		}
	})

	t.Run("brainfuck", func(t *testing.T) {
		compiled := compileChallengeFixture(t, "brainfuck.ir.json")
		cases := map[string][]float64{
			"++.":  {2},
			"+++.": {3},
		}
		for program, want := range cases {
			result := runIRChallengeGraph(t, compiled, graph.Config{Input: map[string]*objects.Value{"program": objects.NewValue(program)}})
			requireIRChallengeCompleted(t, result)
			if got := result.output["result"]; !sameIRChallengeNumberArray(got, want) {
				t.Fatalf("unexpected brainfuck result for %q: %#v", program, got)
			}
		}
	})

	t.Run("frameProtocol", func(t *testing.T) {
		compiled := compileChallengeFixture(t, "frame_protocol.ir.json")
		result := runIRChallengeGraph(t, compiled, graph.Config{})
		requireIRChallengeCompleted(t, result)
		payload := requireIRChallengeObject(t, result.output["result"], "frame protocol result")
		if payload["workerStatus"] != graph.PromiseCompleted {
			t.Fatalf("unexpected worker status: %#v", payload["workerStatus"])
		}
		if payload["sharedPhaseExists"] != true || payload["sharedPhase"] != "started" {
			t.Fatalf("unexpected shared phase: %#v", payload)
		}
		if payload["sharedLocalValueExists"] != true || payload["sharedLocalValue"] != "pong" {
			t.Fatalf("unexpected local shared value: %#v", payload)
		}
		if payload["sharedCargoExistsFound"] != true || payload["sharedCargoExists"] != true {
			t.Fatalf("unexpected shared cargo existence: %#v", payload)
		}
		if payload["sharedCargoValueFound"] != true || payload["sharedCargoValue"] != "pong" {
			t.Fatalf("unexpected shared cargo value: %#v", payload)
		}
	})

	t.Run("durableResume", func(t *testing.T) {
		compiled := compileChallengeFixture(t, "durable_resume.ir.json")
		store := storer.NewMemory()
		first, taskId, checkpointId := runIRChallengeUntilSuspend(t, compiled, graph.Config{Storer: store, ThreadId: "ir-challenge-durable-resume-test"})
		if first.status != graph.RuntimeStatusSuspended {
			t.Fatalf("unexpected first durable status: status=%q reason=%q errors=%#v", first.status, first.reason, first.errors)
		}
		if taskId == "" || checkpointId == "" {
			t.Fatalf("missing durable resume identity: task=%q checkpoint=%q", taskId, checkpointId)
		}
		second := runIRChallengeGraph(t, compiled, graph.Config{
			Storer:       store,
			ThreadId:     "ir-challenge-durable-resume-test",
			CheckpointId: checkpointId,
			ResumeInput: map[string]map[string]*objects.Value{
				taskId: {
					"approved":  objects.NewValue(true),
					"token":     objects.NewValue("resume-ok"),
					"eventData": objects.NewValue(map[string]any{"approved": true, "token": "resume-ok"}),
				},
			},
		})
		requireIRChallengeCompleted(t, second)
		payload := requireIRChallengeObject(t, second.output["result"], "durable result")
		if payload["approved"] != true || payload["resumeToken"] != "resume-ok" {
			t.Fatalf("unexpected resume payload: %#v", payload)
		}
		if payload["sharedPreCountExists"] != true || !sameIRChallengeNumber(payload["sharedPreCount"], 1) {
			t.Fatalf("unexpected durable shared preCount: %#v", payload)
		}
		if payload["cargoExists"] != true {
			t.Fatalf("expected durable cargo to exist: %#v", payload)
		}
	})
}

func compileChallengeFixture(t *testing.T, name string) *graph.Graph {
	t.Helper()
	data, err := ChallengeIRJSON(name)
	if err != nil {
		t.Fatalf("read challenge fixture: %v", err)
	}
	if err := requireChallengeFixtureShape(data); err != nil {
		t.Fatalf("invalid challenge fixture shape: %v", err)
	}
	if _, err := ir.DecodeJSON(data); err != nil {
		t.Fatalf("decode challenge fixture: %v", err)
	}
	compiled, err := ir.NewBuiltin().CompileJSON(data)
	if err != nil {
		t.Fatalf("compile challenge fixture: %v", err)
	}
	return compiled
}

func requireChallengeFixtureShape(data []byte) error {
	var fixture struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		return err
	}
	if len(fixture.Nodes) < 10 {
		return fmt.Errorf("fixture has only %d nodes", len(fixture.Nodes))
	}
	return nil
}

func runIRChallengeGraph(t *testing.T, compiled *graph.Graph, cfg graph.Config) irChallengeRunResult {
	t.Helper()
	return collectIRChallengeRun(t, compiled.Launch(cfg))
}

func runIRChallengeUntilSuspend(t *testing.T, compiled *graph.Graph, cfg graph.Config) (irChallengeRunResult, string, string) {
	t.Helper()
	var taskId string
	var checkpointId string
	result := collectIRChallengeRun(t, compiled.Launch(cfg), func(event graph.Event) {
		if event.Name == graph.TaskStartEvent && objects.ValueTo[string](event.Meta["_executor"]) == "waitForResume" {
			taskId = objects.ValueTo[string](event.Meta["_task_id"])
		}
		if event.Name == graph.SuspendEvent {
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
		}
	})
	return result, taskId, checkpointId
}

func collectIRChallengeRun(t *testing.T, run *graph.Run, extra ...func(graph.Event)) irChallengeRunResult {
	t.Helper()
	result := irChallengeRunResult{}
	if err := run.Range(func(event graph.Event) {
		for _, fn := range extra {
			fn(event)
		}
		switch event.Name {
		case graph.EndEvent:
			result.output = irChallengeValueMapToAny(objects.ValueTo[map[string]*objects.Value](event.Data["output"]))
		case graph.EofEvent:
			result.status = objects.ValueTo[string](event.Data["status"])
			if event.Data["reason"] != nil {
				result.reason = objects.ValueTo[string](event.Data["reason"])
			}
		case graph.ErrEvent, graph.NodeErrEvent:
			result.errors = append(result.errors, irChallengeValueMapToAny(event.Data))
		}
	}); err != nil {
		t.Fatalf("range challenge run: %v", err)
	}
	return result
}

func requireIRChallengeCompleted(t *testing.T, result irChallengeRunResult) {
	t.Helper()
	if result.status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected challenge status: status=%q reason=%q output=%#v errors=%#v", result.status, result.reason, result.output, result.errors)
	}
}

func requireIRChallengeObject(t *testing.T, value any, name string) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s must be object, got %#v", name, value)
	}
	return object
}

func sameIRChallengeNumber(value any, want float64) bool {
	switch value := value.(type) {
	case int:
		return float64(value) == want
	case int64:
		return float64(value) == want
	case float64:
		return value == want
	default:
		return false
	}
}

func sameIRChallengeNumberArray(value any, want []float64) bool {
	values, ok := value.([]any)
	if !ok || len(values) != len(want) {
		return false
	}
	for index, item := range values {
		if !sameIRChallengeNumber(item, want[index]) {
			return false
		}
	}
	return true
}

func irChallengeValueMapToAny(values map[string]*objects.Value) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = irChallengeNormalizeValue(objects.ValueTo[any](value))
	}
	return result
}

func irChallengeNormalizeValue(value any) any {
	switch value := value.(type) {
	case map[string]*objects.Value:
		return irChallengeValueMapToAny(value)
	case map[string]any:
		result := make(map[string]any, len(value))
		for key, item := range value {
			result[key] = irChallengeNormalizeValue(item)
		}
		return result
	case []any:
		result := make([]any, len(value))
		for index, item := range value {
			result[index] = irChallengeNormalizeValue(item)
		}
		return result
	default:
		return value
	}
}
