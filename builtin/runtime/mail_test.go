package runtime

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestPostMailTargetsRunningChildFrame(t *testing.T) {
	childStarted := make(chan struct{})
	releasePrepare := make(chan struct{})
	mailHandled := make(chan struct{})
	var started sync.Once

	g, err := (&graph.Builder{}).
		AddFuncActor("launch", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"launchRouter"}}).
		AddFuncRouter("launchRouter", func(context.Context, map[string]*objects.Value) ([]graph.Route, error) {
			return []graph.Route{{Target: "worker"}, {Target: "prepare"}}, nil
		}, &graph.NodeOptions{Next: []string{"worker", "prepare", "_exit"}}).
		AddFuncActor("worker", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			if err := graph.GetSpirit(ctx).SetFrameName("worker"); err != nil {
				return nil, err
			}
			started.Do(func() { close(childStarted) })
			mails := graph.GetSpirit(ctx).TakeMails([]string{"local"}, true)
			if len(mails) == 1 && objects.ValueTo[string](mails[0].Body["value"]) == "hello" {
				close(mailHandled)
			}
			return nil, nil
		}, &graph.NodeOptions{Dock: true}).
		AddFuncActor("prepare", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			<-releasePrepare
			sp := graph.GetSpirit(ctx)
			frames, err := sp.Frames("")
			if err != nil {
				return nil, err
			}
			for _, frame := range frames {
				if frame.Name == "worker" {
					return map[string]*objects.Value{
						"frameId": objects.NewValue(frame.Id),
						"mails": objects.NewValue([]map[string]any{{
							"type": "local",
							"body": map[string]any{"value": "hello"},
						}}),
					}, nil
				}
			}
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"post"}}).
		AddActor("post", PostMail{}, &graph.NodeOptions{Next: []string{"posted"}}).
		AddFuncActor("posted", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"_exit"}}).
		SetEntry("launch", nil).
		AddAsync("launchRouter", []string{"worker"}).
		AddFuncActor("_exit", nil, nil).
		SetExit("_exit", nil).
		Build("runtime-post-mail")
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}

	run := g.Launch(graph.Config{})
	statusCh := make(chan string, 1)
	go func() {
		_, status, _ := rangeRuntimeRun(t, run)
		statusCh <- status
	}()
	select {
	case <-childStarted:
	case <-time.After(time.Second):
		t.Fatal("child frame did not start")
	}
	close(releasePrepare)
	select {
	case <-mailHandled:
	case <-time.After(time.Second):
		t.Fatal("child frame did not receive mail")
	}
	select {
	case status := <-statusCh:
		if status != graph.RuntimeStatusCompleted {
			t.Fatalf("unexpected status: %q", status)
		}
	case <-time.After(time.Second):
		t.Fatal("graph did not complete")
	}
}

func rangeRuntimeRun(t *testing.T, run *graph.Run) (map[string]any, string, []graph.Event) {
	t.Helper()
	var output map[string]any
	var status string
	var events []graph.Event
	if err := run.Range(func(event graph.Event) {
		events = append(events, event)
		if event.Name == graph.EndEvent {
			output = objects.ValueTo[map[string]any](event.Data["output"])
		}
		if event.Name == graph.EofEvent {
			status = objects.ValueTo[string](event.Data["status"])
		}
	}); err != nil {
		t.Errorf("range events: %v", err)
	}
	return output, status, events
}

func TestPostMailReturnsRuntimeError(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("post", PostMail{}, nil).
		SetEntry("post", nil).
		SetExit("post", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, events := runRuntimeGraph(t, g, graph.Config{Input: map[string]*objects.Value{
		"frameId": objects.NewValue("missing"),
		"mails":   objects.NewValue([]map[string]any{{"type": "message"}}),
	}})
	if status != graph.RuntimeStatusNodeFailed {
		t.Fatalf("unexpected status: %q", status)
	}
	var found bool
	for _, event := range events {
		if event.Name == graph.TaskEndEvent && objects.ValueTo[string](event.Data["err"]) == "frame unavailable: missing" {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing PostMail runtime error: %#v", events)
	}
}

func TestPostMailValidatesInput(t *testing.T) {
	requireNodeError(t, PostMail{}, nil, "input \"frameId\" is required")
	requireNodeError(t, PostMail{}, map[string]*objects.Value{"frameId": objects.NewValue("f0")}, "requires workflow runtime context")
	requireNodeError(t, PostMail{}, map[string]*objects.Value{
		"frameId": objects.NewValue("f0"),
		"mails":   objects.NewValue([]map[string]any{{"type": " "}}),
	}, "requires non-empty type")
	requireNodeError(t, PostMail{}, map[string]*objects.Value{
		"frameId": objects.NewValue("f0"),
		"mails":   objects.NewValue([]map[string]any{{"type": "message", "body": "bad"}}),
	}, "requires workflow runtime context")
	requireNodeError(t, PostMail{}, map[string]*objects.Value{
		"frameId": objects.NewValue("f0"),
		"mails":   objects.NewValue([]graph.Mail{{Type: "message"}}),
	}, "requires workflow runtime context")
}

func TestTakeMailsValidatesInput(t *testing.T) {
	requireNodeError(t, TakeMails{}, nil, "requires a type")
	requireNodeError(t, TakeMails{}, map[string]*objects.Value{"types": objects.NewValue([]string{})}, "requires a type")
	requireNodeError(t, TakeMails{}, map[string]*objects.Value{"types": objects.NewValue([]string{" "})}, "requires non-empty type")
	requireNodeError(t, TakeMails{Types: []string{"local"}}, nil, "requires workflow runtime context")
}
