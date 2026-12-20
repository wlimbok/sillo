package example

import (
	"context"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func NewKeymapWorkflow() (*graph.Graph, error) {
	const (
		sum           = "sum"
		compare       = "compare"
		compareRouter = "compareRouter"
		pass          = "pass"
		fail          = "fail"
	)

	return (&graph.Builder{}).
		AddActor(sum, base.Add{}, &graph.NodeOptions{
			Next: []string{compare},
			Keymaps: map[string]map[string]string{
				compare: {"result": "left"},
			},
		}).
		AddActor(compare, base.NumberGreaterOrEqual{Right: 6}, &graph.NodeOptions{
			Next: []string{compareRouter},
			Keymaps: map[string]map[string]string{
				compareRouter: {"result": "value"},
			},
		}).
		AddRouter(compareRouter, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: pass}},
			"false": {{Target: fail}},
		}}, &graph.NodeOptions{Next: []string{pass, fail}}).
		AddActor(pass, base.Const{Value: "accepted"}, &graph.NodeOptions{
			Next: []string{"_exit"},
			Keymaps: map[string]map[string]string{
				"_exit": {"value": "result"},
			},
		}).
		AddActor(fail, base.Const{Value: "rejected"}, &graph.NodeOptions{
			Next: []string{"_exit"},
			Keymaps: map[string]map[string]string{
				"_exit": {"value": "result"},
			},
		}).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{sum},
			Keymaps: map[string]map[string]string{
				sum: {"left": "left", "right": "right"},
			},
		}).
		AddActor("_exit", nil, nil).
		SetEntry("_entry", nil).
		SetExit("_exit", nil).
		Build("keymap-workflow")
}

func NewPersistentAsyncReuseWorkflow() (*graph.Graph, error) {
	const (
		dispatch         = "dispatch"
		dispatchRouter   = "dispatchRouter"
		worker           = "worker"
		workerMailRouter = "workerMailRouter"
		prepareEvent     = "prepareEvent"
		emit             = "emit"
		terminator       = "terminator"
		workMail         = "work"
		stopMail         = "shutdown"
	)
	routes := map[string][]map[string]any{
		"work": {
			{"left": 1.0, "right": 2.0},
			{"left": 3.0, "right": 4.0},
		},
	}

	return (&graph.Builder{}).
		AddActor(dispatch, base.Const{Value: routes}, &graph.NodeOptions{
			Next: []string{dispatchRouter, "mailbox"},
			Keymaps: map[string]map[string]string{
				dispatchRouter: {"value": "routes"},
			},
		}).
		AddRouter(dispatchRouter, base.MapRoutesRouter{Branches: map[string][]graph.Route{
			"work": {{Target: worker}},
			"_":    {{Target: terminator}},
		}}, &graph.NodeOptions{Next: []string{worker, terminator}}).
		AddFuncActor("mailbox", func(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
			mails := graph.GetSpirit(ctx).TakeMails([]string{workMail, stopMail}, true)
			return map[string]*objects.Value{"mails": objects.NewValue(mails)}, nil
		}, &graph.NodeOptions{Next: []string{workerMailRouter}}).
		AddFuncRouter(workerMailRouter, func(_ context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
			next := []graph.Route{}
			stop := false
			for _, mail := range objects.ValueTo[[]graph.Mail](input["mails"]) {
				switch mail.Type {
				case workMail:
					next = append(next, graph.Route{Target: worker, Payload: mail.Body})
				case stopMail:
					stop = true
				}
			}
			if stop {
				next = append(next, graph.Route{Target: terminator})
			} else {
				next = append(next, graph.Route{Target: "mailbox"})
			}
			return next, nil
		}, &graph.NodeOptions{Next: []string{worker, "mailbox", terminator}}).
		AddFuncActor(worker, func(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			output, err := (base.Add{}).Perform(ctx, input)
			if err != nil {
				return nil, err
			}
			return output, graph.GetSpirit(ctx).SetShared("result", output["result"])
		}, &graph.NodeOptions{
			Dock: true,
			Next: []string{prepareEvent},
		}).
		AddFuncActor(prepareEvent, func(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
			return map[string]*objects.Value{
				"name": objects.NewValue(workMail),
				"data": objects.NewValue(map[string]any{"value": objects.ValueTo[any](input["result"])}),
			}, nil
		}, &graph.NodeOptions{
			Next: []string{emit},
		}).
		AddActor(emit, runtime.EmitEvent{}, nil).
		AddActor(terminator, base.Const{Value: true}, nil).
		SetEntry(dispatch, nil).
		SetExit(terminator, nil).
		AddAsync(dispatchRouter, []string{worker}).
		Build("persistent-async-reuse-workflow")
}
