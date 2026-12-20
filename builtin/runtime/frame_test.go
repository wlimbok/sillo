package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestSetFrameNameUsesInputAndAllowsRenaming(t *testing.T) {
	var got string
	g, err := (&graph.Builder{}).
		AddFuncActor("boot", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Dock: true, Next: []string{"source"}}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"name": objects.NewValue("from-input")}, nil
		}, &graph.NodeOptions{Next: []string{"set"}}).
		AddActor("set", SetFrameName{Name: "from-config"}, &graph.NodeOptions{Next: []string{"rename"}}).
		AddActor("rename", SetFrameName{Name: "renamed"}, &graph.NodeOptions{Next: []string{"verify"}}).
		AddFuncActor("verify", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			got = graph.GetSpirit(ctx).FrameInfo().Name
			return nil, nil
		}, nil).
		AddAsync("boot", []string{"worker"}).
		SetEntry("boot", nil).
		SetExit("boot", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted || got != "renamed" {
		t.Fatalf("unexpected result: status=%q name=%q", status, got)
	}
}

func TestSetFrameNameValidatesInputAndRuntime(t *testing.T) {
	requireNodeError(t, SetFrameName{}, map[string]*objects.Value{"name": objects.NewValue(1)}, "requires workflow runtime context")
	requireNodeError(t, SetFrameName{}, map[string]*objects.Value{"name": objects.NewValue("worker")}, "requires workflow runtime context")
}

func TestSetFrameDesUsesInputAndClears(t *testing.T) {
	var got string
	g, err := (&graph.Builder{}).
		AddFuncActor("boot", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Dock: true, Next: []string{"source"}}).
		AddFuncActor("source", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"des": objects.NewValue("from-input")}, nil
		}, &graph.NodeOptions{Next: []string{"set"}}).
		AddActor("set", SetFrameDes{Des: "from-config"}, &graph.NodeOptions{Next: []string{"replace"}}).
		AddActor("replace", SetFrameDes{Des: "replaced"}, &graph.NodeOptions{Next: []string{"clear"}}).
		AddFuncActor("clear", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"des": objects.NewValue("")}, nil
		}, &graph.NodeOptions{Next: []string{"wipe"}}).
		AddActor("wipe", SetFrameDes{Des: "kept"}, &graph.NodeOptions{Next: []string{"verify"}}).
		AddFuncActor("verify", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			got = graph.GetSpirit(ctx).FrameInfo().Des
			return nil, nil
		}, nil).
		AddAsync("boot", []string{"worker"}).
		SetEntry("boot", nil).
		SetExit("boot", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted || got != "" {
		t.Fatalf("unexpected result: status=%q des=%q", status, got)
	}
}

func TestSetFrameDesRejectsMainFrame(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("set", SetFrameDes{Des: "nope"}, nil).
		SetEntry("set", nil).
		SetExit("set", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, events := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusNodeFailed || !runtimeEventsContain(events, "main frame des cannot be changed") {
		t.Fatalf("main frame des was accepted: status=%q", status)
	}
}

func TestTaskFrameMetaOmitsNameAndDes(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddFuncActor("boot", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Dock: true, Next: []string{"name"}}).
		AddActor("name", SetFrameName{Name: "worker"}, &graph.NodeOptions{Next: []string{"des"}}).
		AddActor("des", SetFrameDes{Des: "note"}, &graph.NodeOptions{Next: []string{"verify"}}).
		AddFuncActor("verify", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, nil).
		AddAsync("boot", []string{"worker"}).
		SetEntry("boot", nil).
		SetExit("boot", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	var frameName, frameDes, frameDock any
	_, status, events := runRuntimeGraph(t, g, graph.Config{})
	for _, event := range events {
		if event.Name == graph.TaskStartEvent && objects.ValueTo[string](event.Meta["_executor"]) == "verify" {
			frame := objects.ValueTo[map[string]any](event.Meta["_frame"])
			frameName = frame["name"]
			frameDes = frame["des"]
			frameDock = frame["dock"]
		}
	}
	if status != graph.RuntimeStatusCompleted || frameName != nil || frameDes != nil || frameDock != "worker" {
		t.Fatalf("status=%q name=%v des=%v dock=%v", status, frameName, frameDes, frameDock)
	}
}

func TestSetFrameMarkUsesInputAndClears(t *testing.T) {
	var got string
	g, err := (&graph.Builder{}).
		AddFuncActor("boot", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Next: []string{"worker"}}).
		AddFuncActor("worker", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return nil, nil
		}, &graph.NodeOptions{Dock: true, Next: []string{"set"}}).
		AddActor("set", SetFrameMark{Mark: "from-config"}, &graph.NodeOptions{Next: []string{"replace"}}).
		AddActor("replace", SetFrameMark{Mark: "replaced"}, &graph.NodeOptions{Next: []string{"clear"}}).
		AddFuncActor("clear", func(context.Context, map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{"mark": objects.NewValue("")}, nil
		}, &graph.NodeOptions{Next: []string{"wipe"}}).
		AddActor("wipe", SetFrameMark{Mark: "kept"}, &graph.NodeOptions{Next: []string{"verify"}}).
		AddFuncActor("verify", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			info := graph.GetSpirit(ctx).FrameInfo()
			if info.Name != "" || info.Des != "" {
				return nil, fmt.Errorf("mark changed name or des: %#v", info)
			}
			got = info.Mark
			return nil, nil
		}, nil).
		AddAsync("boot", []string{"worker"}).
		SetEntry("boot", nil).
		SetExit("boot", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, _ := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusCompleted || got != "" {
		t.Fatalf("unexpected result: status=%q mark=%q", status, got)
	}
}

func TestSetFrameMarkRejectsMainFrame(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("set", SetFrameMark{Mark: "nope"}, nil).
		SetEntry("set", nil).
		SetExit("set", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	_, status, events := runRuntimeGraph(t, g, graph.Config{})
	if status != graph.RuntimeStatusNodeFailed || !runtimeEventsContain(events, "main frame mark cannot be changed") {
		t.Fatalf("main frame mark was accepted: status=%q", status)
	}
}

func TestSetFrameMarkValidatesRuntime(t *testing.T) {
	requireNodeError(t, SetFrameMark{}, map[string]*objects.Value{"mark": objects.NewValue(1)}, "requires workflow runtime context")
	requireNodeError(t, SetFrameMark{}, map[string]*objects.Value{"mark": objects.NewValue("note")}, "requires workflow runtime context")
}

func TestSetFrameDesValidatesRuntime(t *testing.T) {
	requireNodeError(t, SetFrameDes{}, map[string]*objects.Value{"des": objects.NewValue(1)}, "requires workflow runtime context")
	requireNodeError(t, SetFrameDes{}, map[string]*objects.Value{"des": objects.NewValue("note")}, "requires workflow runtime context")
}

func runtimeEventsContain(events []graph.Event, text string) bool {
	for _, event := range events {
		if event.Name != graph.NodeErrEvent {
			continue
		}
		for _, value := range event.Data {
			failure := objects.ValueTo[map[string]*objects.Value](value)
			if strings.Contains(objects.ValueTo[string](failure["message"]), text) {
				return true
			}
		}
	}
	return false
}
