package example

import (
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
	"github.com/wlimbok/sillo/storer"
)

type challengeRunResult struct {
	output map[string]any
	status string
	reason string
	errors []any
	events []graph.Event
	run    *graph.Run
}

func TestChallengeBuildersRun(t *testing.T) {
	t.Run("fibonacci", func(t *testing.T) {
		g, err := NewFibonacciChallenge()
		if err != nil {
			t.Fatalf("build challenge graph: %v", err)
		}
		cases := map[int]float64{
			0:  0,
			1:  1,
			10: 55,
		}
		for input, want := range cases {
			result := runChallengeGraph(t, g, graph.Config{Input: map[string]*objects.Value{"n": objects.NewValue(input)}})
			requireCompleted(t, result)
			if got := result.output["result"]; !sameNumber(got, want) {
				t.Fatalf("unexpected fibonacci result for %d: %#v", input, got)
			}
		}
	})

	t.Run("quicksort", func(t *testing.T) {
		g, err := NewQuickSortChallenge()
		if err != nil {
			t.Fatalf("build challenge graph: %v", err)
		}
		cases := []struct {
			input []any
			want  []float64
		}{
			{input: []any{3, 1, 2}, want: []float64{1, 2, 3}},
			{input: []any{}, want: []float64{}},
			{input: []any{5, -1, 5, 0}, want: []float64{-1, 0, 5, 5}},
		}
		for _, tt := range cases {
			result := runChallengeGraph(t, g, graph.Config{Input: map[string]*objects.Value{"values": objects.NewValue(tt.input)}})
			requireCompleted(t, result)
			if got := result.output["result"]; !sameNumberArray(got, tt.want) {
				t.Fatalf("unexpected quicksort result for %#v: %#v", tt.input, got)
			}
		}
	})

	t.Run("brainfuck", func(t *testing.T) {
		g, err := NewBrainfuckChallenge()
		if err != nil {
			t.Fatalf("build challenge graph: %v", err)
		}
		cases := map[string][]float64{
			"++.":  {2},
			"+++.": {3},
		}
		for program, want := range cases {
			result := runChallengeGraph(t, g, graph.Config{Input: map[string]*objects.Value{"program": objects.NewValue(program)}})
			requireCompleted(t, result)
			if got := result.output["result"]; !sameNumberArray(got, want) {
				t.Fatalf("unexpected brainfuck result for %q: %#v", program, got)
			}
		}
	})

	t.Run("frameProtocol", func(t *testing.T) {
		g, err := NewFrameProtocolChallenge()
		if err != nil {
			t.Fatalf("build challenge graph: %v", err)
		}
		result := runChallengeGraph(t, g, graph.Config{})
		requireCompleted(t, result)
		payload := requireObject(t, result.output["result"], "frame protocol result")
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
		g, err := NewDurableResumeChallenge()
		if err != nil {
			t.Fatalf("build challenge graph: %v", err)
		}
		store := storer.NewMemory()
		first, taskId, checkpointId := runChallengeUntilSuspend(t, g, graph.Config{Storer: store, ThreadId: "challenge-durable-resume-test"})
		if first.status != graph.RuntimeStatusSuspended {
			t.Fatalf("unexpected first durable status: status=%q reason=%q errors=%#v", first.status, first.reason, first.errors)
		}
		if taskId == "" || checkpointId == "" {
			t.Fatalf("missing durable resume identity: task=%q checkpoint=%q", taskId, checkpointId)
		}
		second := runChallengeGraph(t, g, graph.Config{
			Storer:       store,
			ThreadId:     "challenge-durable-resume-test",
			CheckpointId: checkpointId,
			ResumeInput: map[string]map[string]*objects.Value{
				taskId: {
					"approved":  objects.NewValue(true),
					"token":     objects.NewValue("resume-ok"),
					"eventData": objects.NewValue(map[string]any{"approved": true, "token": "resume-ok"}),
				},
			},
		})
		requireCompleted(t, second)
		payload := requireObject(t, second.output["result"], "durable result")
		if payload["approved"] != true || payload["resumeToken"] != "resume-ok" {
			t.Fatalf("unexpected resume payload: %#v", payload)
		}
		if payload["sharedPreCountExists"] != true || !sameNumber(payload["sharedPreCount"], 1) {
			t.Fatalf("unexpected durable shared preCount: %#v", payload)
		}
		if payload["cargoExists"] != true {
			t.Fatalf("expected durable cargo to exist: %#v", payload)
		}
	})
}

func runChallengeGraph(t *testing.T, g *graph.Graph, cfg graph.Config) challengeRunResult {
	t.Helper()
	return collectChallengeRun(t, g.Launch(cfg))
}

func runChallengeUntilSuspend(t *testing.T, g *graph.Graph, cfg graph.Config) (challengeRunResult, string, string) {
	t.Helper()
	var taskId string
	var checkpointId string
	result := collectChallengeRun(t, g.Launch(cfg), func(event graph.Event) {
		if event.Name == graph.TaskStartEvent && objects.ValueTo[string](event.Meta["_executor"]) == "waitForResume" {
			taskId = objects.ValueTo[string](event.Meta["_task_id"])
		}
		if event.Name == graph.SuspendEvent {
			checkpointId = objects.ValueTo[string](event.Meta["_checkpoint_id"])
		}
	})
	return result, taskId, checkpointId
}

func collectChallengeRun(t *testing.T, run *graph.Run, extra ...func(graph.Event)) challengeRunResult {
	t.Helper()
	result := challengeRunResult{run: run}
	if err := run.Range(func(event graph.Event) {
		result.events = append(result.events, event)
		for _, fn := range extra {
			fn(event)
		}
		switch event.Name {
		case graph.EndEvent:
			result.output = valueMapToAny(objects.ValueTo[map[string]*objects.Value](event.Data["output"]))
		case graph.EofEvent:
			result.status = objects.ValueTo[string](event.Data["status"])
			if event.Data["reason"] != nil {
				result.reason = objects.ValueTo[string](event.Data["reason"])
			}
		case graph.ErrEvent, graph.NodeErrEvent:
			result.errors = append(result.errors, eventDataToAny(event.Data))
		}
	}); err != nil {
		t.Fatalf("range challenge run: %v", err)
	}
	return result
}

func requireCompleted(t *testing.T, result challengeRunResult) {
	t.Helper()
	if result.status != graph.RuntimeStatusCompleted {
		t.Fatalf("unexpected challenge status: status=%q reason=%q output=%#v errors=%#v", result.status, result.reason, result.output, result.errors)
	}
}

func requireObject(t *testing.T, value any, name string) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("%s must be object, got %#v", name, value)
	}
	return object
}

func sameNumber(value any, want float64) bool {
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

func sameNumberArray(value any, want []float64) bool {
	values, ok := value.([]any)
	if !ok || len(values) != len(want) {
		return false
	}
	for index, item := range values {
		if !sameNumber(item, want[index]) {
			return false
		}
	}
	return true
}

func valueMapToAny(values map[string]*objects.Value) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = normalizeValue(objects.ValueTo[any](value))
	}
	return result
}

func eventDataToAny(values map[string]*objects.Value) map[string]any {
	result := make(map[string]any, len(values))
	for key, value := range values {
		result[key] = normalizeValue(objects.ValueTo[any](value))
	}
	return result
}

func normalizeValue(value any) any {
	switch value := value.(type) {
	case map[string]*objects.Value:
		return valueMapToAny(value)
	case []any:
		result := make([]any, len(value))
		for index, item := range value {
			result[index] = normalizeValue(item)
		}
		return result
	default:
		return value
	}
}
