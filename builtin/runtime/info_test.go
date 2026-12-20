package runtime

import (
	"context"
	"testing"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestGetRuntimeInfo(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("info", GetRuntimeInfo{}, nil).
		SetEntry("info", nil).
		SetExit("info", nil).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	frameInfo, _ := output["frameInfo"].(map[string]any)
	path, _ := frameInfo["path"].([]any)
	if status != graph.RuntimeStatusCompleted || frameInfo["id"] != graph.MainFrameId || len(path) != 0 || output["nodeName"] != "info" {
		t.Fatalf("unexpected runtime info: status=%q output=%#v", status, output)
	}
	if opId, _ := output["opId"].(string); opId == "" {
		t.Fatalf("missing operation id: %#v", output)
	}
}

func TestListFramesIncludesAsyncChild(t *testing.T) {
	g, err := (&graph.Builder{}).
		AddActor("source", base.Const{Value: true}, &graph.NodeOptions{Next: []string{"sourceRouter"}}).
		AddRouter("sourceRouter", base.BoolRouter{Branches: map[string][]graph.Route{
			"true": {
				{Target: "frames", As: "frameResult"},
				{Target: "promise", Payload: map[string]*objects.Value{"name": objects.NewValue("frameResult")}, Await: []string{"frameResult"}},
			},
			"false": {},
		}}, &graph.NodeOptions{Next: []string{"frames", "promise"}}).
		AddFuncActor("frames", graph.ActorFunc(func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			if err := graph.GetSpirit(ctx).SetFrameName("worker"); err != nil {
				return nil, err
			}
			return (ListFrames{}).Perform(ctx, input)
		}), &graph.NodeOptions{Dock: true}).
		AddActor("promise", GetPromise{}, nil).
		SetEntry("source", nil).
		SetExit("promise", nil).
		AddAsync("sourceRouter", []string{"frames"}).
		Build()
	if err != nil {
		t.Fatalf("build graph: %v", err)
	}
	output, status, _ := runRuntimeGraph(t, g, graph.Config{})
	promiseResult, _ := output["result"].(map[string]any)
	frames, _ := promiseResult["frames"].([]any)
	if status != graph.RuntimeStatusCompleted || len(frames) != 2 {
		t.Fatalf("unexpected frames: status=%q output=%#v", status, output)
	}
	child, _ := frames[1].(map[string]any)
	path, _ := child["path"].([]any)
	if child["name"] != "worker" || child["parentId"] != graph.MainFrameId || child["dock"] != "frames" || child["async"] != true || len(path) != 1 {
		t.Fatalf("unexpected child frame: %#v", child)
	}
}

func TestRuntimeInfoRejectsMissingContext(t *testing.T) {
	requireNodeError(t, GetRuntimeInfo{}, nil, "requires workflow runtime context")
	requireNodeError(t, ListFrames{}, nil, "requires workflow runtime context")
}
