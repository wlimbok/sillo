package example

import (
	"context"
	"embed"
	"fmt"

	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

//go:embed *.ir.json
var challengeIRFiles embed.FS

func ChallengeIRJSON(name string) ([]byte, error) {
	data, err := challengeIRFiles.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("read challenge IR %s: %w", name, err)
	}
	return data, nil
}

func valueMap(values map[string]any) map[string]*objects.Value {
	if values == nil {
		return nil
	}
	result := make(map[string]*objects.Value, len(values))
	for key, value := range values {
		result[key] = objects.NewValue(value)
	}
	return result
}

type challengeRouterFactory func(branches map[string][]graph.Route) (graph.Router, string)

type challengeRouterFunc func(context.Context, map[string]*objects.Value) ([]graph.Route, error)

func (f challengeRouterFunc) Select(ctx context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
	return f(ctx, input)
}

func newChallengeBoolRouter(branches map[string][]graph.Route) (graph.Router, string) {
	return base.BoolRouter{Branches: branches}, "value"
}

func newChallengeStringSwitchRouter(branches map[string][]graph.Route) (graph.Router, string) {
	return base.SwitchRouter[string]{Branches: branches}, "value"
}

func newChallengeStringPayloadRouter(keys []string) challengeRouterFactory {
	return func(branches map[string][]graph.Route) (graph.Router, string) {
		return challengeRouterFunc(func(ctx context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
			routes, err := (base.SwitchRouter[string]{Branches: branches}).Select(ctx, input)
			if err != nil {
				return nil, err
			}
			payload := make(map[string]*objects.Value, len(keys))
			for _, key := range keys {
				if value := input[key]; value != nil {
					payload[key] = value
				}
			}
			for index := range routes {
				if routes[index].Payload == nil {
					routes[index].Payload = valueMapToValues(payload)
				}
			}
			return routes, nil
		}), "value"
	}
}

func newChallengeBoolPayloadRouter(keys []string) challengeRouterFactory {
	return func(branches map[string][]graph.Route) (graph.Router, string) {
		return challengeRouterFunc(func(ctx context.Context, input map[string]*objects.Value) ([]graph.Route, error) {
			routes, err := (base.BoolRouter{Branches: branches}).Select(ctx, input)
			if err != nil {
				return nil, err
			}
			payload := make(map[string]*objects.Value, len(keys))
			for _, key := range keys {
				if value := input[key]; value != nil {
					payload[key] = value
				}
			}
			for index := range routes {
				if routes[index].Payload == nil {
					routes[index].Payload = valueMapToValues(payload)
				}
			}
			return routes, nil
		}), "value"
	}
}

func valueMapToValues(values map[string]*objects.Value) map[string]*objects.Value {
	if values == nil {
		return nil
	}
	result := make(map[string]*objects.Value, len(values))
	for key, value := range values {
		result[key] = value
	}
	return result
}

func newChallengeMapRoutesRouter(branches map[string][]graph.Route) (graph.Router, string) {
	return base.MapRoutesRouter{Branches: branches}, "routes"
}

func challengeRouteTargets(branches map[string][]graph.Route) []string {
	targets := []string{}
	seen := map[string]struct{}{}
	for _, routes := range branches {
		for _, route := range routes {
			if _, exists := seen[route.Target]; exists {
				continue
			}
			seen[route.Target] = struct{}{}
			targets = append(targets, route.Target)
		}
	}
	return targets
}

func addRoutedActor(b *graph.Builder, name string, actor graph.Actor, options *graph.NodeOptions, sourceKey string, branches map[string][]graph.Route, factory challengeRouterFactory) *graph.Builder {
	routerName := name + "Router"
	router, fixedKey := factory(branches)
	actorOptions := &graph.NodeOptions{Next: []string{routerName}}
	if sourceKey != fixedKey {
		actorOptions.Keymaps = map[string]map[string]string{
			routerName: {sourceKey: fixedKey},
		}
	}
	var keymaps map[string]map[string]string
	if options != nil {
		actorOptions.Dock = options.Dock
		actorOptions.Policy = options.Policy
		actorOptions.Next = append(append([]string{}, options.Next...), routerName)
		keymaps = options.Keymaps
	}
	return b.AddActor(name, actor, actorOptions).
		AddRouter(routerName, router, &graph.NodeOptions{
			Next:    challengeRouteTargets(branches),
			Keymaps: keymaps,
		})
}

func BrainfuckChallengeIRJSON() ([]byte, error) {
	return ChallengeIRJSON("brainfuck.ir.json")
}

func NewBrainfuckChallenge() (*graph.Graph, error) {
	b := (&graph.Builder{})
	validationStateKeys := []string{"program", "vDepth", "vIndex"}
	brainfuckStateKeys := []string{"program", "tape", "output", "pc", "pointer", "input", "inputPos", "vDepth", "vIndex"}
	brainfuckDispatchKeys := []string{"program", "tape", "output", "pc", "pointer", "input", "inputPos", "vDepth", "vIndex", "instruction", "cell"}

	b.AddActor("separator", base.Const{Value: ""}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"splitProgram": {"value": "separator"},
		},
	})
	b.AddActor("zero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"backwardDepthDone": {"value": "right"},
			"closeCellNonZero":  {"value": "right"},
			"forwardDepthDone":  {"value": "right"},
			"inputEOFSet":       nil,
			"leftAtZero":        {"value": "right"},
			"openCellZero":      {"value": "right"},
			"returnOutput":      {"value": "start"},
			"rightAppend":       nil,
			"validateCanClose":  {"value": "right"},
			"validateDepthZero": {"value": "right"},
		},
	})
	b.AddActor("one", base.Const{Value: 1}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"backwardDepthDec":   {"value": "right"},
			"backwardDepthInc":   {"value": "right"},
			"backwardIndexClose": {"value": "right"},
			"backwardIndexOpen":  {"value": "right"},
			"backwardIndexOther": {"value": "right"},
			"backwardResumePC":   {"value": "right"},
			"backwardStart":      {"value": "right"},
			"backwardState":      {"value": "scanDepth"},
			"forwardDepthDec":    {"value": "right"},
			"forwardDepthInc":    {"value": "right"},
			"forwardIndexClose":  {"value": "right"},
			"forwardIndexOpen":   {"value": "right"},
			"forwardIndexOther":  {"value": "right"},
			"forwardResumePC":    {"value": "right"},
			"forwardState":       {"value": "scanDepth"},
			"inputIncrement":     {"value": "right"},
			"leftPointer":        {"value": "right"},
			"nextPC":             {"value": "right"},
			"plusAdd":            {"value": "right"},
			"rightPointer":       {"value": "right"},
			"validateCloseDepth": {"value": "right"},
			"validateCloseIndex": {"value": "right"},
			"validateOpenDepth":  {"value": "right"},
			"validateOpenIndex":  {"value": "right"},
			"validateOtherIndex": {"value": "right"},
		},
	})
	b.AddActor("twoFiftyFive", base.Const{Value: 255}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"minusAdd": {"value": "right"},
		},
	})
	b.AddActor("twoFiftySix", base.Const{Value: 256}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"minusWrap": {"value": "right"},
			"plusWrap":  {"value": "right"},
		},
	})
	b.AddActor("truth", base.Const{Value: true}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"backwardNextClose": {"value": "continue"},
			"backwardNextOpen":  {"value": "continue"},
			"backwardNextOther": {"value": "continue"},
			"backwardResume":    {"value": "continue"},
			"forwardNextClose":  {"value": "continue"},
			"forwardNextOpen":   {"value": "continue"},
			"forwardNextOther":  {"value": "continue"},
			"forwardResume":     {"value": "continue"},
			"inputEOFNext":      {"value": "continue"},
			"inputNext":         {"value": "continue"},
			"leftGrowNext":      {"value": "continue"},
			"leftKeepNext":      {"value": "continue"},
			"minusNext":         {"value": "continue"},
			"noopNext":          {"value": "continue"},
			"outputNext":        {"value": "continue"},
			"plusNext":          {"value": "continue"},
			"rightGrowNext":     {"value": "continue"},
			"rightKeepNext":     {"value": "continue"},
			"validateNextClose": {"value": "continue"},
			"validateNextOpen":  {"value": "continue"},
			"validateNextOther": {"value": "continue"},
		},
	})
	b.AddActor("falsehood", base.Const{Value: false}, nil)
	b.AddActor("zeroTape", base.Const{Value: []any{0}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "tape"},
		},
	})
	b.AddActor("zeroOutput", base.Const{Value: []any{}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "output"},
		},
	})
	b.AddActor("singletonZero", base.Const{Value: []any{0}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"leftPrepend": {"value": "left"},
		},
	})
	b.AddActor("vIndexZero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"validateState": {"value": "vIndex"},
		},
	})
	b.AddActor("vDepthZeroValue", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"validateState": {"value": "vDepth"},
		},
	})
	b.AddActor("pcZero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "pc"},
		},
	})
	b.AddActor("pointerZero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "pointer"},
		},
	})
	b.AddActor("inputPosZero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "inputPos"},
		},
	})
	b.AddActor("splitProgram", base.StringSplit{}, &graph.NodeOptions{
		Next: []string{"validateState"},
		Keymaps: map[string]map[string]string{
			"validateState": {"result": "program"},
		},
	})
	b.AddActor("validateState", base.Pass{}, &graph.NodeOptions{
		Next: []string{"validateLength"},
		Keymaps: map[string]map[string]string{
			"state":              nil,
			"validateCanClose":   {"vDepth": "left"},
			"validateChar":       {"program": "array", "vIndex": "index"},
			"validateCloseDepth": {"vDepth": "left"},
			"validateCloseIndex": {"vIndex": "left"},
			"validateDepthZero":  {"vDepth": "left"},
			"validateDone":       {"vIndex": "left"},
			"validateLength":     {"program": "value"},
			"validateNextClose":  nil,
			"validateNextOpen":   nil,
			"validateNextOther":  nil,
			"validateOpenDepth":  {"vDepth": "left"},
			"validateOpenIndex":  {"vIndex": "left"},
			"validateOtherIndex": {"vIndex": "left"},
		},
	})
	b.AddActor("validateLength", base.LengthOf{}, &graph.NodeOptions{
		Next: []string{"validateDone"},
		Keymaps: map[string]map[string]string{
			"validateDone": {"result": "right"},
		},
	})
	addRoutedActor(b, "validateDone", base.Logic{Operator: "gte"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "validateChar"}},
		"true":  []graph.Route{graph.Route{Target: "validateDepthZero"}},
	}, newChallengeBoolRouter)
	addRoutedActor(b, "validateChar", base.ArrayGetItem{}, nil, "result", map[string][]graph.Route{
		"[": []graph.Route{graph.Route{Target: "validateOpenDepth"}},
		"]": []graph.Route{graph.Route{Target: "validateCanClose"}},
		"_": []graph.Route{graph.Route{Target: "validateOtherIndex"}},
	}, newChallengeStringPayloadRouter(validationStateKeys))
	b.AddActor("validateOpenDepth", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"validateOpenIndex"},
		Keymaps: map[string]map[string]string{
			"validateNextOpen": {"result": "vDepth"},
		},
	})
	b.AddActor("validateOpenIndex", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"validateNextOpen"},
		Keymaps: map[string]map[string]string{
			"validateNextOpen": {"result": "vIndex"},
		},
	})
	addRoutedActor(b, "validateCanClose", base.Logic{Operator: "gt"}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"assertCanClose": {"result": "condition"},
		},
	}, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "assertCanClose"}},
		"true":  []graph.Route{graph.Route{Target: "validateCloseDepth"}},
	}, newChallengeBoolRouter)
	b.AddActor("validateCloseDepth", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"validateCloseIndex"},
		Keymaps: map[string]map[string]string{
			"validateNextClose": {"result": "vDepth"},
		},
	})
	b.AddActor("validateCloseIndex", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"validateNextClose"},
		Keymaps: map[string]map[string]string{
			"validateNextClose": {"result": "vIndex"},
		},
	})
	b.AddActor("validateOtherIndex", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"validateNextOther"},
		Keymaps: map[string]map[string]string{
			"validateNextOther": {"result": "vIndex"},
		},
	})
	b.AddActor("validateDepthZero", base.Logic{Operator: "eq"}, &graph.NodeOptions{
		Next: []string{"assertBalanced"},
		Keymaps: map[string]map[string]string{
			"assertBalanced": {"result": "condition"},
		},
	})
	b.AddActor("assertBalanced", base.Assert{Message: "program has unmatched opening bracket"}, &graph.NodeOptions{
		Next: []string{"state"},
	})
	b.AddActor("assertCanClose", base.Assert{Message: "program has unmatched closing bracket"}, nil)
	addRoutedActor(b, "validateNextOpen", base.Pass{}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"validateState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "validateState"}},
	}, newChallengeBoolPayloadRouter(validationStateKeys))
	addRoutedActor(b, "validateNextClose", base.Pass{}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"validateState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "validateState"}},
	}, newChallengeBoolPayloadRouter(validationStateKeys))
	addRoutedActor(b, "validateNextOther", base.Pass{}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"validateState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "validateState"}},
	}, newChallengeBoolPayloadRouter(validationStateKeys))
	b.AddActor("state", base.Pass{}, &graph.NodeOptions{
		Next: []string{"programLength"},
		Keymaps: map[string]map[string]string{
			"appendOutput":    {"output": "array", "program": "", "tape": "", "pc": "", "pointer": "", "input": "", "inputPos": "", "vDepth": "", "vIndex": ""},
			"backwardResume":  nil,
			"backwardStart":   {"pc": "left"},
			"backwardState":   nil,
			"cell":            {"pointer": "index", "tape": "array"},
			"forwardResume":   nil,
			"forwardState":    nil,
			"hasInstruction":  {"pc": "left"},
			"inputAvailable":  {"inputPos": "left"},
			"inputEOFNext":    nil,
			"inputEOFSet":     {"pointer": "index", "tape": "array"},
			"inputIncrement":  {"inputPos": "left"},
			"inputItem":       {"input": "array", "inputPos": "index"},
			"inputLength":     {"input": "value"},
			"inputNext":       nil,
			"inputSet":        {"pointer": "index", "tape": "array"},
			"instruction":     {"pc": "index", "program": "array"},
			"leftAtZero":      {"pointer": "left"},
			"leftGrowNext":    nil,
			"leftKeepNext":    nil,
			"leftPointer":     {"pointer": "left"},
			"leftPrepend":     {"tape": "right", "program": "", "output": "", "pc": "", "pointer": "", "input": "", "inputPos": "", "vDepth": "", "vIndex": ""},
			"minusNext":       nil,
			"minusSet":        {"pointer": "index", "tape": "array"},
			"nextPC":          {"pc": "left"},
			"noopNext":        nil,
			"outputNext":      nil,
			"plusNext":        nil,
			"plusSet":         {"pointer": "index", "tape": "array"},
			"programLength":   {"program": "value", "value": "_value"},
			"returnOutput":    {"output": "array"},
			"rightAppend":     {"tape": "array", "program": "", "output": "", "pc": "", "pointer": "", "input": "", "inputPos": "", "vDepth": "", "vIndex": ""},
			"rightGrowNext":   nil,
			"rightKeepNext":   nil,
			"rightPointer":    {"pointer": "left"},
			"rightTapeLength": {"tape": "value"},
		},
	})
	b.AddActor("programLength", base.LengthOf{}, &graph.NodeOptions{
		Next: []string{"hasInstruction"},
		Keymaps: map[string]map[string]string{
			"hasInstruction": {"result": "right"},
		},
	})
	addRoutedActor(b, "hasInstruction", base.Logic{Operator: "lt"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "returnOutput"}},
		"true":  []graph.Route{graph.Route{Target: "instruction"}},
	}, newChallengeBoolRouter)
	b.AddActor("returnOutput", base.ArraySlice{}, &graph.NodeOptions{
		Next: []string{"_exit"},
		Keymaps: map[string]map[string]string{
			"_exit": {"result": "result"},
		},
	})
	b.AddActor("instruction", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{"cell"},
		Keymaps: map[string]map[string]string{
			"dispatch": {"result": "instruction"},
		},
	})
	b.AddActor("cell", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{"nextPC"},
		Keymaps: map[string]map[string]string{
			"dispatch": {"result": "cell"},
		},
	})
	b.AddActor("nextPC", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"dispatch"},
		Keymaps: map[string]map[string]string{
			"forwardState":  {"result": "scanPC"},
			"inputEOFNext":  {"result": "pc"},
			"inputNext":     {"result": "pc"},
			"leftGrowNext":  {"result": "pc"},
			"leftKeepNext":  {"result": "pc"},
			"minusNext":     {"result": "pc"},
			"noopNext":      {"result": "pc"},
			"outputNext":    {"result": "pc"},
			"plusNext":      {"result": "pc"},
			"rightGrowNext": {"result": "pc"},
			"rightKeepNext": {"result": "pc"},
		},
	})
	addRoutedActor(b, "dispatch", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"appendOutput":     {"cell": "value"},
			"closeCellNonZero": {"cell": "left"},
			"minusAdd":         {"cell": "left"},
			"openCellZero":     {"cell": "left"},
			"plusAdd":          {"cell": "left"},
		},
	}, "instruction", map[string][]graph.Route{
		"+": []graph.Route{graph.Route{Target: "plusAdd"}},
		",": []graph.Route{graph.Route{Target: "inputLength"}},
		"-": []graph.Route{graph.Route{Target: "minusAdd"}},
		".": []graph.Route{graph.Route{Target: "appendOutput"}},
		"<": []graph.Route{graph.Route{Target: "leftAtZero"}},
		">": []graph.Route{graph.Route{Target: "rightPointer"}},
		"[": []graph.Route{graph.Route{Target: "openCellZero"}},
		"]": []graph.Route{graph.Route{Target: "closeCellNonZero"}},
		"_": []graph.Route{graph.Route{Target: "noopNext"}},
	}, newChallengeStringPayloadRouter(brainfuckDispatchKeys))
	b.AddActor("plusAdd", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"plusWrap"},
		Keymaps: map[string]map[string]string{
			"plusWrap": {"result": "left"},
		},
	})
	b.AddActor("plusWrap", base.Calculate{Operator: "mod"}, &graph.NodeOptions{
		Next: []string{"plusSet"},
		Keymaps: map[string]map[string]string{
			"plusSet": {"result": "value"},
		},
	})
	b.AddActor("plusSet", base.ArraySetItem{}, &graph.NodeOptions{
		Next: []string{"plusNext"},
		Keymaps: map[string]map[string]string{
			"plusNext": {"result": "tape"},
		},
	})
	addRoutedActor(b, "plusNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	b.AddActor("minusAdd", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"minusWrap"},
		Keymaps: map[string]map[string]string{
			"minusWrap": {"result": "left"},
		},
	})
	b.AddActor("minusWrap", base.Calculate{Operator: "mod"}, &graph.NodeOptions{
		Next: []string{"minusSet"},
		Keymaps: map[string]map[string]string{
			"minusSet": {"result": "value"},
		},
	})
	b.AddActor("minusSet", base.ArraySetItem{}, &graph.NodeOptions{
		Next: []string{"minusNext"},
		Keymaps: map[string]map[string]string{
			"minusNext": {"result": "tape"},
		},
	})
	addRoutedActor(b, "minusNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	b.AddActor("appendOutput", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"outputNext"},
		Keymaps: map[string]map[string]string{
			"outputNext": {"result": "output"},
		},
	})
	addRoutedActor(b, "outputNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "noopNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	b.AddActor("rightPointer", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"rightTapeLength"},
		Keymaps: map[string]map[string]string{
			"rightGrowNext": {"result": "pointer"},
			"rightKeepNext": {"result": "pointer"},
			"rightNeedGrow": {"result": "left"},
		},
	})
	b.AddActor("rightTapeLength", base.LengthOf{}, &graph.NodeOptions{
		Next: []string{"rightNeedGrow"},
		Keymaps: map[string]map[string]string{
			"rightNeedGrow": {"result": "right"},
		},
	})
	addRoutedActor(b, "rightNeedGrow", base.Logic{Operator: "gte"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "rightKeepNext"}},
		"true":  []graph.Route{graph.Route{Target: "rightAppend"}},
	}, newChallengeBoolRouter)
	b.AddActor("rightAppend", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"rightGrowNext"},
		Keymaps: map[string]map[string]string{
			"rightGrowNext": {"result": "tape"},
		},
	})
	addRoutedActor(b, "rightGrowNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "rightKeepNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "leftAtZero", base.Logic{Operator: "eq"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "leftPointer"}},
		"true":  []graph.Route{graph.Route{Target: "leftPrepend"}},
	}, newChallengeBoolRouter)
	b.AddActor("leftPrepend", base.ArrayConcat{}, &graph.NodeOptions{
		Next: []string{"leftGrowNext"},
		Keymaps: map[string]map[string]string{
			"leftGrowNext": {"result": "tape"},
		},
	})
	b.AddActor("leftPointer", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"leftKeepNext"},
		Keymaps: map[string]map[string]string{
			"leftKeepNext": {"result": "pointer"},
		},
	})
	addRoutedActor(b, "leftGrowNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "leftKeepNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	b.AddActor("inputLength", base.LengthOf{}, &graph.NodeOptions{
		Next: []string{"inputAvailable"},
		Keymaps: map[string]map[string]string{
			"inputAvailable": {"result": "right"},
		},
	})
	addRoutedActor(b, "inputAvailable", base.Logic{Operator: "lt"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "inputEOFSet"}},
		"true":  []graph.Route{graph.Route{Target: "inputItem"}},
	}, newChallengeBoolRouter)
	b.AddActor("inputItem", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{"inputSet"},
		Keymaps: map[string]map[string]string{
			"inputSet": {"result": "value"},
		},
	})
	b.AddActor("inputSet", base.ArraySetItem{}, &graph.NodeOptions{
		Next: []string{"inputIncrement"},
		Keymaps: map[string]map[string]string{
			"inputNext": {"result": "tape"},
		},
	})
	b.AddActor("inputIncrement", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"inputNext"},
		Keymaps: map[string]map[string]string{
			"inputNext": {"result": "inputPos"},
		},
	})
	b.AddActor("inputEOFSet", base.ArraySetItem{}, &graph.NodeOptions{
		Next: []string{"inputEOFNext"},
		Keymaps: map[string]map[string]string{
			"inputEOFNext": {"result": "tape"},
		},
	})
	addRoutedActor(b, "inputNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "inputEOFNext", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "openCellZero", base.Logic{Operator: "eq"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "noopNext"}},
		"true":  []graph.Route{graph.Route{Target: "forwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("forwardState", base.Pass{}, &graph.NodeOptions{
		Next: []string{"forwardChar"},
		Keymaps: map[string]map[string]string{
			"forwardChar":       {"program": "array", "scanPC": "index"},
			"forwardDepthDec":   {"scanDepth": "left"},
			"forwardDepthInc":   {"scanDepth": "left"},
			"forwardIndexClose": {"scanPC": "left"},
			"forwardIndexOpen":  {"scanPC": "left"},
			"forwardIndexOther": {"scanPC": "left"},
			"forwardNextClose":  nil,
			"forwardNextOpen":   nil,
			"forwardNextOther":  nil,
			"forwardResumePC":   {"scanPC": "left"},
		},
	})
	addRoutedActor(b, "forwardChar", base.ArrayGetItem{}, nil, "result", map[string][]graph.Route{
		"[": []graph.Route{graph.Route{Target: "forwardDepthInc"}},
		"]": []graph.Route{graph.Route{Target: "forwardDepthDec"}},
		"_": []graph.Route{graph.Route{Target: "forwardIndexOther"}},
	}, newChallengeStringSwitchRouter)
	b.AddActor("forwardDepthInc", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"forwardIndexOpen"},
		Keymaps: map[string]map[string]string{
			"forwardNextOpen": {"result": "scanDepth"},
		},
	})
	b.AddActor("forwardIndexOpen", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"forwardNextOpen"},
		Keymaps: map[string]map[string]string{
			"forwardNextOpen": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "forwardNextOpen", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"forwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "forwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("forwardDepthDec", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"forwardDepthDone"},
		Keymaps: map[string]map[string]string{
			"forwardDepthDone": {"result": "left"},
			"forwardNextClose": {"result": "scanDepth"},
		},
	})
	addRoutedActor(b, "forwardDepthDone", base.Logic{Operator: "eq"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "forwardIndexClose"}},
		"true":  []graph.Route{graph.Route{Target: "forwardResumePC"}},
	}, newChallengeBoolRouter)
	b.AddActor("forwardIndexClose", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"forwardNextClose"},
		Keymaps: map[string]map[string]string{
			"forwardNextClose": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "forwardNextClose", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"forwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "forwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("forwardIndexOther", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"forwardNextOther"},
		Keymaps: map[string]map[string]string{
			"forwardNextOther": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "forwardNextOther", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"forwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "forwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("forwardResumePC", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"forwardResume"},
		Keymaps: map[string]map[string]string{
			"forwardResume": {"result": "pc"},
		},
	})
	addRoutedActor(b, "forwardResume", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	addRoutedActor(b, "closeCellNonZero", base.Logic{Operator: "ne"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "noopNext"}},
		"true":  []graph.Route{graph.Route{Target: "backwardStart"}},
	}, newChallengeBoolRouter)
	b.AddActor("backwardStart", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"backwardState"},
		Keymaps: map[string]map[string]string{
			"backwardState": {"result": "scanPC"},
		},
	})
	b.AddActor("backwardState", base.Pass{}, &graph.NodeOptions{
		Next: []string{"backwardChar"},
		Keymaps: map[string]map[string]string{
			"backwardChar":       {"program": "array", "scanPC": "index"},
			"backwardDepthDec":   {"scanDepth": "left"},
			"backwardDepthInc":   {"scanDepth": "left"},
			"backwardIndexClose": {"scanPC": "left"},
			"backwardIndexOpen":  {"scanPC": "left"},
			"backwardIndexOther": {"scanPC": "left"},
			"backwardNextClose":  nil,
			"backwardNextOpen":   nil,
			"backwardNextOther":  nil,
			"backwardResumePC":   {"scanPC": "left"},
		},
	})
	addRoutedActor(b, "backwardChar", base.ArrayGetItem{}, nil, "result", map[string][]graph.Route{
		"[": []graph.Route{graph.Route{Target: "backwardDepthDec"}},
		"]": []graph.Route{graph.Route{Target: "backwardDepthInc"}},
		"_": []graph.Route{graph.Route{Target: "backwardIndexOther"}},
	}, newChallengeStringSwitchRouter)
	b.AddActor("backwardDepthInc", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"backwardIndexClose"},
		Keymaps: map[string]map[string]string{
			"backwardNextClose": {"result": "scanDepth"},
		},
	})
	b.AddActor("backwardIndexClose", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"backwardNextClose"},
		Keymaps: map[string]map[string]string{
			"backwardNextClose": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "backwardNextClose", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"backwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "backwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("backwardDepthDec", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"backwardDepthDone"},
		Keymaps: map[string]map[string]string{
			"backwardDepthDone": {"result": "left"},
			"backwardNextOpen":  {"result": "scanDepth"},
		},
	})
	addRoutedActor(b, "backwardDepthDone", base.Logic{Operator: "eq"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "backwardIndexOpen"}},
		"true":  []graph.Route{graph.Route{Target: "backwardResumePC"}},
	}, newChallengeBoolRouter)
	b.AddActor("backwardIndexOpen", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"backwardNextOpen"},
		Keymaps: map[string]map[string]string{
			"backwardNextOpen": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "backwardNextOpen", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"backwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "backwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("backwardIndexOther", base.Calculate{Operator: "sub"}, &graph.NodeOptions{
		Next: []string{"backwardNextOther"},
		Keymaps: map[string]map[string]string{
			"backwardNextOther": {"result": "scanPC"},
		},
	})
	addRoutedActor(b, "backwardNextOther", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"backwardState": nil,
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "backwardState"}},
	}, newChallengeBoolRouter)
	b.AddActor("backwardResumePC", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"backwardResume"},
		Keymaps: map[string]map[string]string{
			"backwardResume": {"result": "pc"},
		},
	})
	addRoutedActor(b, "backwardResume", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"program": "program", "tape": "tape", "output": "output", "pc": "pc", "pointer": "pointer", "input": "input", "inputPos": "inputPos"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolPayloadRouter(brainfuckStateKeys))
	b.AddActor("_entry", nil, &graph.NodeOptions{
		Next: []string{
			"separator",
			"zero",
			"one",
			"twoFiftyFive",
			"twoFiftySix",
			"truth",
			"falsehood",
			"zeroTape",
			"zeroOutput",
			"singletonZero",
			"vIndexZero",
			"vDepthZeroValue",
			"pcZero",
			"pointerZero",
			"inputPosZero",
			"splitProgram",
		},
		Keymaps: map[string]map[string]string{
			"splitProgram":  {"program": "value"},
			"validateState": nil,
		},
	})
	b.SetEntry("_entry", nil)
	b.AddActor("_exit", nil, nil)
	b.SetExit("_exit", nil)
	return b.Build("challenge-brainfuck")
}

func DurableResumeChallengeIRJSON() ([]byte, error) {
	return ChallengeIRJSON("durable_resume.ir.json")
}

func NewDurableResumeChallenge() (*graph.Graph, error) {
	b := (&graph.Builder{})

	b.AddActor("seedValues", base.Const{Value: map[string]any{"seedRunLabel": "before-suspend", "seeded": true}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"emitBefore": {"value": "data"},
		},
	})
	b.AddActor("seedRunLabel", base.Const{Value: "before-suspend"}, &graph.NodeOptions{
		Next: []string{"setSeedRunLabel"},
		Keymaps: map[string]map[string]string{
			"setSeedRunLabel": {"value": "value"},
		},
	})
	b.AddActor("seedRunLabelSharedKey", base.Const{Value: "seedRunLabel"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setSeedRunLabel": {"value": "key"},
		},
	})
	b.AddActor("setSeedRunLabel", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"seeded"},
	})
	b.AddActor("seeded", base.Const{Value: true}, &graph.NodeOptions{
		Next: []string{"setSeeded"},
		Keymaps: map[string]map[string]string{
			"setSeeded": {"value": "value"},
		},
	})
	b.AddActor("seededSharedKey", base.Const{Value: "seeded"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setSeeded": {"value": "key"},
		},
	})
	b.AddActor("setSeeded", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"incrementValues"},
	})
	b.AddActor("incrementValues", base.Const{Value: 1}, &graph.NodeOptions{
		Next: []string{"addPreCount"},
		Keymaps: map[string]map[string]string{
			"addPreCount": {"value": "value"},
		},
	})
	b.AddActor("preCountSharedKey", base.Const{Value: "preCount"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"addPreCount": {"value": "key"},
		},
	})
	b.AddActor("addPreCount", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"cargoKey"},
	})
	b.AddActor("cargoKey", base.Const{Value: "frameCargo"}, &graph.NodeOptions{
		Next: []string{"cargoValue"},
		Keymaps: map[string]map[string]string{
			"getCargoAfter": {"value": "key"},
			"setCargo":      {"value": "key"},
		},
	})
	b.AddActor("cargoValue", base.Const{Value: map[string]any{"source": "before-suspend", "survives": true}}, &graph.NodeOptions{
		Next: []string{"setCargo"},
		Keymaps: map[string]map[string]string{
			"setCargo": {"value": "value"},
		},
	})
	b.AddActor("setCargo", runtime.SetCargo{}, &graph.NodeOptions{
		Next: []string{"preEventName"},
	})
	b.AddActor("preEventName", base.Const{Value: "durable.pre"}, &graph.NodeOptions{
		Next: []string{"emitBefore"},
		Keymaps: map[string]map[string]string{
			"emitBefore": {"value": "name"},
		},
	})
	b.AddActor("emitBefore", runtime.EmitEvent{}, &graph.NodeOptions{
		Next: []string{"suspendTrigger"},
	})
	addRoutedActor(b, "suspendTrigger", base.Const{Value: true}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"waitForResume": {"challenge": "challenge", "reason": "reason"},
		},
	}, "value", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "waitForResume", Payload: valueMap(map[string]any{"challenge": "durable-resume", "reason": "await-operator"})}},
	}, newChallengeBoolRouter)
	b.AddActor("waitForResume", runtime.Suspend{}, &graph.NodeOptions{
		Next: []string{"preCountKey"},
		Keymaps: map[string]map[string]string{
			"collect":   {"approved": "approved", "token": "resumeToken"},
			"emitAfter": {"eventData": "data"},
		},
	})
	b.AddActor("preCountKey", base.Const{Value: "preCount"}, &graph.NodeOptions{
		Next: []string{"getPreCountAfter"},
		Keymaps: map[string]map[string]string{
			"getPreCountAfter": {"value": "key"},
		},
	})
	b.AddActor("getPreCountAfter", runtime.GetOneShared{}, &graph.NodeOptions{
		Next: []string{"getCargoAfter"},
		Keymaps: map[string]map[string]string{
			"collect": {"exists": "sharedPreCountExists", "value": "sharedPreCount"},
		},
	})
	b.AddActor("getCargoAfter", runtime.GetCargo{}, &graph.NodeOptions{
		Next: []string{"postEventName"},
		Keymaps: map[string]map[string]string{
			"collect": {"exists": "cargoExists", "value": "cargoValue"},
		},
	})
	b.AddActor("postEventName", base.Const{Value: "durable.post"}, &graph.NodeOptions{
		Next: []string{"emitAfter"},
		Keymaps: map[string]map[string]string{
			"emitAfter": {"value": "name"},
		},
	})
	b.AddActor("emitAfter", runtime.EmitEvent{}, &graph.NodeOptions{
		Next: []string{"historyAfter"},
	})
	b.AddActor("historyAfter", runtime.ListEventHistory{}, &graph.NodeOptions{
		Next: []string{"collect"},
		Keymaps: map[string]map[string]string{
			"collect": {"events": "events"},
		},
	})
	b.AddActor("collect", base.ObjectFrom{}, &graph.NodeOptions{
		Next: []string{"_exit"},
		Keymaps: map[string]map[string]string{
			"_exit": {"result": "result"},
		},
	})
	b.AddActor("_entry", nil, &graph.NodeOptions{
		Next: []string{
			"seedValues",
			"seedRunLabel",
			"seedRunLabelSharedKey",
			"seededSharedKey",
			"preCountSharedKey",
		},
	})
	b.SetEntry("_entry", nil)
	b.AddActor("_exit", nil, nil)
	b.SetExit("_exit", nil)
	return b.Build("challenge-durable-resume")
}

func FibonacciChallengeIRJSON() ([]byte, error) {
	return ChallengeIRJSON("fibonacci.ir.json")
}

func NewFibonacciChallenge() (*graph.Graph, error) {
	b := (&graph.Builder{})

	b.AddActor("zeroI", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"nonNegative": {"value": "right"},
			"return":      {"value": "right"},
			"state":       {"value": "i"},
		},
	})
	b.AddActor("zeroA", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"state": {"value": "a"},
		},
	})
	b.AddActor("one", base.Const{Value: 1}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"increment": {"value": "right"},
			"state":     {"value": "b"},
		},
	})
	b.AddActor("limit", base.Const{Value: 78}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"withinLimit": {"value": "right"},
		},
	})
	b.AddActor("truth", base.Const{Value: true}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"next": {"value": "continue"},
		},
	})
	b.AddActor("floorN", base.Calculate{Operator: "floor"}, &graph.NodeOptions{
		Next: []string{"isInteger"},
		Keymaps: map[string]map[string]string{
			"isInteger": {"result": "right"},
		},
	})
	b.AddActor("isInteger", base.Logic{Operator: "eq"}, &graph.NodeOptions{
		Next: []string{"validLower"},
		Keymaps: map[string]map[string]string{
			"validLower": {"result": "left"},
		},
	})
	b.AddActor("nonNegative", base.Logic{Operator: "gte"}, &graph.NodeOptions{
		Next: []string{"validLower"},
		Keymaps: map[string]map[string]string{
			"validLower": {"result": "right"},
		},
	})
	b.AddActor("withinLimit", base.Logic{Operator: "lte"}, &graph.NodeOptions{
		Next: []string{"valid"},
		Keymaps: map[string]map[string]string{
			"valid": {"result": "right"},
		},
	})
	b.AddActor("validLower", base.Logic{Operator: "and"}, &graph.NodeOptions{
		Next: []string{"valid"},
		Keymaps: map[string]map[string]string{
			"valid": {"result": "left"},
		},
	})
	b.AddActor("valid", base.Logic{Operator: "and"}, &graph.NodeOptions{
		Next: []string{"assertValid"},
		Keymaps: map[string]map[string]string{
			"assertValid": {"result": "condition"},
		},
	})
	b.AddActor("assertValid", base.Assert{Message: "n must be an integer from 0 through 78"}, &graph.NodeOptions{
		Next: []string{"state"},
	})
	b.AddActor("state", base.Pass{}, &graph.NodeOptions{
		Next: []string{"done"},
		Keymaps: map[string]map[string]string{
			"done":      {"i": "left", "n": "right"},
			"increment": {"i": "left"},
			"next":      {"b": "a", "n": "n"},
			"return":    {"a": "left"},
			"sum":       {"a": "left", "b": "right"},
		},
	})
	addRoutedActor(b, "done", base.Logic{Operator: "gte"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "sum"}, graph.Route{Target: "increment"}},
		"true":  []graph.Route{graph.Route{Target: "return"}},
	}, newChallengeBoolRouter)
	b.AddActor("sum", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"next"},
		Keymaps: map[string]map[string]string{
			"next": {"result": "b"},
		},
	})
	b.AddActor("increment", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"next"},
		Keymaps: map[string]map[string]string{
			"next": {"result": "i"},
		},
	})
	addRoutedActor(b, "next", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"state": {"a": "a", "b": "b", "i": "i", "n": "n"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "state"}},
	}, newChallengeBoolRouter)
	b.AddActor("return", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Next: []string{"_exit"},
		Keymaps: map[string]map[string]string{
			"_exit": {"result": "result"},
		},
	})
	b.AddActor("_entry", nil, &graph.NodeOptions{
		Next: []string{
			"zeroI",
			"zeroA",
			"one",
			"limit",
			"truth",
			"floorN",
			"nonNegative",
			"withinLimit",
		},
		Keymaps: map[string]map[string]string{
			"floorN":      {"n": "left"},
			"isInteger":   {"n": "left"},
			"nonNegative": {"n": "left"},
			"state":       {"n": "n"},
			"withinLimit": {"n": "left"},
		},
	})
	b.SetEntry("_entry", nil)
	b.AddActor("_exit", nil, nil)
	b.SetExit("_exit", nil)
	return b.Build("challenge-fibonacci")
}

func FrameProtocolChallengeIRJSON() ([]byte, error) {
	return ChallengeIRJSON("frame_protocol.ir.json")
}

func NewFrameProtocolChallenge() (*graph.Graph, error) {
	b := (&graph.Builder{})

	b.AddActor("initValues", base.Const{Value: "started"}, &graph.NodeOptions{
		Next: []string{"setInitialShared"},
		Keymaps: map[string]map[string]string{
			"setInitialShared": {"value": "value"},
		},
	})
	b.AddActor("initialSharedKey", base.Const{Value: "phase"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setInitialShared": {"value": "key"},
		},
	})
	b.AddActor("setInitialShared", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"launch"},
	})
	addRoutedActor(b, "launch", base.Const{Value: true}, nil, "value", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "worker", As: "worker"}, graph.Route{Target: "listFrames"}, graph.Route{Target: "getWorkerPromise", Payload: valueMap(map[string]any{"name": "worker"}), Await: []string{"worker"}}},
	}, newChallengeBoolRouter)
	b.AddActor("listFrames", runtime.ListFrames{}, &graph.NodeOptions{
		Next: []string{"getWorkerFrame"},
		Keymaps: map[string]map[string]string{
			"getWorkerFrame": {"frames": "array"},
			"summary":        {"frames": "frames"},
		},
	})
	b.AddActor("frameIndex", base.Const{Value: 1}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"getWorkerFrame": {"value": "index"},
		},
	})
	b.AddActor("getWorkerFrame", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{"getWorkerFrameId"},
		Keymaps: map[string]map[string]string{
			"getWorkerFrameId": {"result": "object"},
		},
	})
	b.AddActor("idKey", base.Const{Value: "id"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"getWorkerFrameId": {"value": "key"},
		},
	})
	b.AddActor("getWorkerFrameId", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{"postLocal"},
		Keymaps: map[string]map[string]string{
			"postLocal": {"result": "frameId"},
			"summary":   {"result": "frameId"},
		},
	})
	b.AddActor("localMail", base.Const{Value: []any{map[string]any{"body": map[string]any{"value": "pong"}, "type": "local"}}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"postLocal": {"value": "mails"},
		},
	})
	b.AddActor("postLocal", runtime.PostMail{}, nil)
	b.AddActor("getWorkerPromise", runtime.GetPromise{}, &graph.NodeOptions{
		Next: []string{"mainCargo"},
		Keymaps: map[string]map[string]string{
			"summary": {"error": "workerError", "result": "workerResult", "status": "workerStatus"},
		},
	})
	b.AddActor("mainCargoKey", base.Const{Value: "local"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"mainCargo": {"value": "key"},
		},
	})
	b.AddActor("mainCargo", runtime.GetCargo{}, &graph.NodeOptions{
		Next: []string{"sharedKey"},
		Keymaps: map[string]map[string]string{
			"summary": {"exists": "mainCargoExists", "value": "mainCargoValue"},
		},
	})
	b.AddActor("sharedKey", base.Const{Value: "phase"}, &graph.NodeOptions{
		Next: []string{"shared"},
		Keymaps: map[string]map[string]string{
			"shared": {"value": "key"},
		},
	})
	b.AddActor("shared", runtime.GetOneShared{}, &graph.NodeOptions{
		Next: []string{"sharedLocalValueKey"},
		Keymaps: map[string]map[string]string{
			"summary": {"exists": "sharedPhaseExists", "value": "sharedPhase"},
		},
	})
	b.AddActor("sharedLocalValueKey", base.Const{Value: "localValue"}, &graph.NodeOptions{
		Next: []string{"sharedLocalValue"},
		Keymaps: map[string]map[string]string{
			"sharedLocalValue": {"value": "key"},
		},
	})
	b.AddActor("sharedLocalValue", runtime.GetOneShared{}, &graph.NodeOptions{
		Next: []string{"sharedCargoExistsKey"},
		Keymaps: map[string]map[string]string{
			"summary": {"exists": "sharedLocalValueExists", "value": "sharedLocalValue"},
		},
	})
	b.AddActor("sharedCargoExistsKey", base.Const{Value: "cargoExists"}, &graph.NodeOptions{
		Next: []string{"sharedCargoExists"},
		Keymaps: map[string]map[string]string{
			"sharedCargoExists": {"value": "key"},
		},
	})
	b.AddActor("sharedCargoExists", runtime.GetOneShared{}, &graph.NodeOptions{
		Next: []string{"sharedCargoValueKey"},
		Keymaps: map[string]map[string]string{
			"summary": {"exists": "sharedCargoExistsFound", "value": "sharedCargoExists"},
		},
	})
	b.AddActor("sharedCargoValueKey", base.Const{Value: "cargoValue"}, &graph.NodeOptions{
		Next: []string{"sharedCargoValue"},
		Keymaps: map[string]map[string]string{
			"sharedCargoValue": {"value": "key"},
		},
	})
	b.AddActor("sharedCargoValue", runtime.GetOneShared{}, &graph.NodeOptions{
		Next: []string{"history"},
		Keymaps: map[string]map[string]string{
			"summary": {"exists": "sharedCargoValueFound", "value": "sharedCargoValue"},
		},
	})
	b.AddActor("history", runtime.ListEventHistory{}, &graph.NodeOptions{
		Next: []string{"summary"},
		Keymaps: map[string]map[string]string{
			"summary": {"events": "events"},
		},
	})
	b.AddActor("summary", base.ObjectFrom{}, &graph.NodeOptions{
		Next: []string{"_exit"},
		Keymaps: map[string]map[string]string{
			"_exit": {"result": "result"},
		},
	})
	addRoutedActor(b, "worker", base.Const{Value: true}, &graph.NodeOptions{
		Dock: true,

		Next: []string{
			"workerReadyName",
			"zero",
			"bodyKey",
			"valueKey",
			"cargoKey",
			"localValueSharedKey",
			"cargoExistsSharedKey",
			"cargoValueSharedKey",
			"localEventName",
			"localInbox",
		},
	}, "value", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "hold", As: "release", Await: []string{"release"}}},
	}, newChallengeBoolRouter)
	b.AddActor("hold", base.Const{Value: "released"}, &graph.NodeOptions{
		Next: []string{"workerDone"},
		Keymaps: map[string]map[string]string{
			"workerDone": {"value": "released"},
		},
	})
	b.AddActor("workerReadyName", base.Const{Value: "worker_waiting"}, &graph.NodeOptions{
		Next: []string{"workerReady"},
		Keymaps: map[string]map[string]string{
			"workerReady": {"value": "name"},
		},
	})
	b.AddActor("workerReady", runtime.EmitEvent{}, nil)
	b.AddActor("localInbox", runtime.TakeMails{Types: []string{"local"}, Wait: true}, &graph.NodeOptions{
		Next: []string{"getMail"},
		Keymaps: map[string]map[string]string{
			"getMail": {"mails": "array"},
		},
	})
	b.AddActor("zero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"getMail": {"value": "index"},
		},
	})
	b.AddActor("bodyKey", base.Const{Value: "Body"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"getBody": {"value": "key"},
		},
	})
	b.AddActor("valueKey", base.Const{Value: "value"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"getValue": {"value": "key"},
		},
	})
	b.AddActor("cargoKey", base.Const{Value: "local"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"readLocalCargo": {"value": "key"},
			"setLocalCargo":  {"value": "key"},
		},
	})
	b.AddActor("getMail", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{"getBody"},
		Keymaps: map[string]map[string]string{
			"getBody": {"result": "object"},
		},
	})
	b.AddActor("getBody", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{"getValue"},
		Keymaps: map[string]map[string]string{
			"getValue": {"result": "object"},
		},
	})
	b.AddActor("getValue", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{
			"setLocalCargo",
			"setLocalValueShared",
		},
		Keymaps: map[string]map[string]string{
			"localValues":         {"result": "localValue"},
			"setLocalCargo":       {"result": "value"},
			"setLocalValueShared": {"result": "value"},
		},
	})
	b.AddActor("setLocalCargo", runtime.SetCargo{}, &graph.NodeOptions{
		Next: []string{"readLocalCargo"},
	})
	b.AddActor("readLocalCargo", runtime.GetCargo{}, &graph.NodeOptions{
		Next: []string{
			"localValues",
			"cargoExistsTrue",
		},
		Keymaps: map[string]map[string]string{
			"localValues":         {"exists": "cargoExists", "value": "cargoValue"},
			"setCargoValueShared": {"value": "value"},
			"workerDone":          {"exists": "cargoExists", "value": "cargoValue"},
		},
	})
	b.AddActor("localValues", base.ObjectFrom{}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"emitLocal": {"result": "data"},
		},
	})
	b.AddActor("localValueSharedKey", base.Const{Value: "localValue"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setLocalValueShared": {"value": "key"},
		},
	})
	b.AddActor("setLocalValueShared", runtime.SetShared{}, nil)
	b.AddActor("cargoExistsTrue", base.Const{Value: true}, &graph.NodeOptions{
		Next: []string{"setCargoExistsShared"},
		Keymaps: map[string]map[string]string{
			"setCargoExistsShared": {"value": "value"},
		},
	})
	b.AddActor("cargoExistsSharedKey", base.Const{Value: "cargoExists"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setCargoExistsShared": {"value": "key"},
		},
	})
	b.AddActor("setCargoExistsShared", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"setCargoValueShared"},
	})
	b.AddActor("cargoValueSharedKey", base.Const{Value: "cargoValue"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"setCargoValueShared": {"value": "key"},
		},
	})
	b.AddActor("setCargoValueShared", runtime.SetShared{}, &graph.NodeOptions{
		Next: []string{"emitLocal"},
	})
	b.AddActor("localEventName", base.Const{Value: "local_mail_handled"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"emitLocal": {"value": "name"},
		},
	})
	b.AddActor("emitLocal", runtime.EmitEvent{}, &graph.NodeOptions{
		Next: []string{"ackTrue"},
	})
	addRoutedActor(b, "ackTrue", base.Const{Value: true}, nil, "value", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "ackDone", As: "release"}},
	}, newChallengeBoolRouter)
	b.AddActor("ackDone", base.Const{Value: "ack"}, nil)
	b.AddActor("workerDone", base.ObjectFrom{}, nil)
	b.AddActor("_entry", nil, &graph.NodeOptions{
		Next: []string{
			"initValues",
			"initialSharedKey",
			"frameIndex",
			"idKey",
			"localMail",
			"mainCargoKey",
		},
	})
	b.SetEntry("_entry", nil)
	b.AddActor("_exit", nil, nil)
	b.SetExit("_exit", nil)
	b.SetAsyncBook(map[string][]string{"launchRouter": {"worker"}})
	return b.Build("challenge-frame-protocol")
}

func QuickSortChallengeIRJSON() ([]byte, error) {
	return ChallengeIRJSON("quicksort.ir.json")
}

func NewQuickSortChallenge() (*graph.Graph, error) {
	b := (&graph.Builder{})

	b.AddActor("rootTrue", base.Const{Value: true}, &graph.NodeOptions{
		Next: []string{"root"},
		Keymaps: map[string]map[string]string{
			"root": {"value": "call"},
		},
	})
	addRoutedActor(b, "root", base.Pass{}, nil, "call", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "sort", As: "root"}, graph.Route{Target: "rootPromise", Payload: valueMap(map[string]any{"name": "root"}), Await: []string{"root"}}},
	}, newChallengeBoolRouter)
	b.AddActor("rootPromise", runtime.GetPromise{}, &graph.NodeOptions{
		Next: []string{"rootResult"},
		Keymaps: map[string]map[string]string{
			"rootResult": {"result": "object"},
		},
	})
	b.AddActor("rootResultKey", base.Const{Value: "result"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"rootResult": {"value": "key"},
		},
	})
	b.AddActor("rootResult", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{"_exit"},
		Keymaps: map[string]map[string]string{
			"_exit": {"result": "result"},
		},
	})
	b.AddActor("sort", base.Pass{}, &graph.NodeOptions{
		Dock: true,
		Next: []string{
			"zero",
			"one",
			"truth",
			"emptyLeft",
			"emptyRight",
			"emptyPayloads",
			"readsPayloads",
			"promiseResultKey",
			"numberType",
			"length",
		},
		Keymaps: map[string]map[string]string{
			"length":         {"values": "value"},
			"partitionState": {"values": "values"},
			"pivot":          {"values": "array"},
			"returnBase":     {"values": "array"},
		},
	})
	b.AddActor("zero", base.Const{Value: 0}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"copyLeft":   {"value": "start"},
			"copyRight":  {"value": "start"},
			"empty":      {"value": "right"},
			"pivot":      {"value": "index"},
			"returnBase": {"value": "start"},
		},
	})
	b.AddActor("one", base.Const{Value: 1}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"base":           {"value": "right"},
			"increment":      {"value": "right"},
			"partitionState": {"value": "index"},
		},
	})
	b.AddActor("truth", base.Const{Value: true}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"nextLeft":  {"value": "continue"},
			"nextRight": {"value": "continue"},
		},
	})
	b.AddActor("emptyLeft", base.Const{Value: []any{}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"partitionState": {"value": "lower"},
		},
	})
	b.AddActor("emptyRight", base.Const{Value: []any{}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"partitionState": {"value": "upper"},
		},
	})
	b.AddActor("emptyPayloads", base.Const{Value: []any{}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"leftPayloads":  {"value": "array"},
			"rightPayloads": {"value": "array"},
		},
	})
	b.AddActor("readsPayloads", base.Const{Value: []any{map[string]any{}}}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"routeMap": {"value": "reads"},
		},
	})
	b.AddActor("promiseResultKey", base.Const{Value: "result"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"sortedLeft":  {"value": "key"},
			"sortedRight": {"value": "key"},
		},
	})
	b.AddActor("length", base.LengthOf{}, &graph.NodeOptions{
		Next: []string{"empty"},
		Keymaps: map[string]map[string]string{
			"base":          {"result": "left"},
			"empty":         {"result": "left"},
			"partitionDone": {"result": "right"},
		},
	})
	b.AddActor("numberType", base.Const{Value: "number"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"pivotIsNumber": {"value": "right"},
		},
	})
	addRoutedActor(b, "empty", base.Logic{Operator: "eq"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "pivot"}},
		"true":  []graph.Route{graph.Route{Target: "returnBase"}},
	}, newChallengeBoolRouter)
	b.AddActor("pivotType", base.TypeOf{}, &graph.NodeOptions{
		Next: []string{"pivotIsNumber"},
		Keymaps: map[string]map[string]string{
			"pivotIsNumber": {"result": "left"},
		},
	})
	b.AddActor("pivotIsNumber", base.Logic{Operator: "eq"}, &graph.NodeOptions{
		Next: []string{"assertPivotNumber"},
		Keymaps: map[string]map[string]string{
			"assertPivotNumber": {"result": "condition"},
		},
	})
	b.AddActor("assertPivotNumber", base.Assert{Message: "QuickSort values must be numbers"}, &graph.NodeOptions{
		Next: []string{"base"},
	})
	addRoutedActor(b, "base", base.Logic{Operator: "lte"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "partitionState", Payload: valueMap(map[string]any{})}},
		"true":  []graph.Route{graph.Route{Target: "returnBase", Payload: valueMap(map[string]any{})}},
	}, newChallengeBoolRouter)
	b.AddActor("returnBase", base.ArraySlice{}, nil)
	b.AddActor("pivot", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{
			"pivotArray",
			"pivotType",
		},
		Keymaps: map[string]map[string]string{
			"partitionState": {"result": "pivot"},
			"pivotArray":     {"result": "pivot"},
			"pivotType":      {"result": "value"},
		},
	})
	b.AddActor("pivotArray", base.ArrayFrom{}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"concatLeft": {"result": "right", "keys": ""},
		},
	})
	b.AddActor("partitionState", base.Pass{}, &graph.NodeOptions{
		Next: []string{"partitionDone"},
		Keymaps: map[string]map[string]string{
			"appendLeft":    {"lower": "array", "index": "", "pivot": "", "upper": "", "value": "", "values": ""},
			"appendRight":   {"upper": "array", "index": "", "lower": "", "pivot": "", "value": "", "values": ""},
			"copyLeft":      {"lower": "array"},
			"copyRight":     {"upper": "array"},
			"current":       {"index": "index", "values": "array"},
			"increment":     {"index": "left"},
			"less":          {"pivot": "right"},
			"nextLeft":      {"pivot": "pivot", "upper": "upper", "values": "values"},
			"nextRight":     {"lower": "lower", "pivot": "pivot", "values": "values"},
			"partitionDone": {"index": "left"},
		},
	})
	addRoutedActor(b, "partitionDone", base.Logic{Operator: "gte"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "current"}},
		"true":  []graph.Route{graph.Route{Target: "copyLeft"}, graph.Route{Target: "copyRight"}},
	}, newChallengeBoolRouter)
	b.AddActor("current", base.ArrayGetItem{}, &graph.NodeOptions{
		Next: []string{
			"less",
			"increment",
		},
		Keymaps: map[string]map[string]string{
			"appendLeft":  {"result": "value"},
			"appendRight": {"result": "value"},
			"less":        {"result": "left"},
		},
	})
	addRoutedActor(b, "less", base.Logic{Operator: "lt"}, nil, "result", map[string][]graph.Route{
		"false": []graph.Route{graph.Route{Target: "appendRight", Payload: valueMap(map[string]any{})}},
		"true":  []graph.Route{graph.Route{Target: "appendLeft", Payload: valueMap(map[string]any{})}},
	}, newChallengeBoolRouter)
	b.AddActor("increment", base.Calculate{Operator: "add"}, &graph.NodeOptions{
		Keymaps: map[string]map[string]string{
			"nextLeft":  {"result": "index"},
			"nextRight": {"result": "index"},
		},
	})
	b.AddActor("appendLeft", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"nextLeft"},
		Keymaps: map[string]map[string]string{
			"nextLeft": {"result": "lower"},
		},
	})
	b.AddActor("appendRight", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"nextRight"},
		Keymaps: map[string]map[string]string{
			"nextRight": {"result": "upper"},
		},
	})
	addRoutedActor(b, "nextLeft", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"partitionState": {"index": "index", "lower": "lower", "pivot": "pivot", "upper": "upper", "values": "values"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "partitionState"}},
	}, newChallengeBoolRouter)
	addRoutedActor(b, "nextRight", base.Pass{}, &graph.NodeOptions{

		Keymaps: map[string]map[string]string{
			"partitionState": {"index": "index", "lower": "lower", "pivot": "pivot", "upper": "upper", "values": "values"},
		},
	}, "continue", map[string][]graph.Route{
		"false": []graph.Route{},
		"true":  []graph.Route{graph.Route{Target: "partitionState"}},
	}, newChallengeBoolRouter)
	b.AddActor("copyLeft", base.ArraySlice{}, &graph.NodeOptions{
		Next: []string{"leftPayload"},
		Keymaps: map[string]map[string]string{
			"leftPayload": {"result": "values"},
		},
	})
	b.AddActor("copyRight", base.ArraySlice{}, &graph.NodeOptions{
		Next: []string{"rightPayload"},
		Keymaps: map[string]map[string]string{
			"rightPayload": {"result": "values"},
		},
	})
	b.AddActor("leftPayload", base.ObjectFrom{}, &graph.NodeOptions{
		Next: []string{"leftPayloads"},
		Keymaps: map[string]map[string]string{
			"leftPayloads": {"result": "value", "keys": ""},
		},
	})
	b.AddActor("rightPayload", base.ObjectFrom{}, &graph.NodeOptions{
		Next: []string{"rightPayloads"},
		Keymaps: map[string]map[string]string{
			"rightPayloads": {"result": "value", "keys": ""},
		},
	})
	b.AddActor("leftPayloads", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"routeMap"},
		Keymaps: map[string]map[string]string{
			"routeMap": {"result": "left"},
		},
	})
	b.AddActor("rightPayloads", base.ArrayAppendItem{}, &graph.NodeOptions{
		Next: []string{"routeMap"},
		Keymaps: map[string]map[string]string{
			"routeMap": {"result": "right"},
		},
	})
	addRoutedActor(b, "routeMap", base.ObjectFrom{}, nil, "result", map[string][]graph.Route{
		"_":     []graph.Route{},
		"left":  []graph.Route{graph.Route{Target: "sort", As: "left"}},
		"reads": []graph.Route{graph.Route{Target: "getLeft", Payload: valueMap(map[string]any{"name": "left"}), Await: []string{"left", "right"}}, graph.Route{Target: "getRight", Payload: valueMap(map[string]any{"name": "right"}), Await: []string{"left", "right"}}},
		"right": []graph.Route{graph.Route{Target: "sort", As: "right"}},
	}, newChallengeMapRoutesRouter)
	b.AddActor("getLeft", runtime.GetPromise{}, &graph.NodeOptions{
		Next: []string{"sortedLeft"},
		Keymaps: map[string]map[string]string{
			"sortedLeft": {"result": "object"},
		},
	})
	b.AddActor("getRight", runtime.GetPromise{}, &graph.NodeOptions{
		Next: []string{"sortedRight"},
		Keymaps: map[string]map[string]string{
			"sortedRight": {"result": "object"},
		},
	})
	b.AddActor("sortedLeft", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{"joinSorted"},
		Keymaps: map[string]map[string]string{
			"joinSorted": {"result": "sortedLower"},
		},
	})
	b.AddActor("sortedRight", base.ObjectGetField{}, &graph.NodeOptions{
		Next: []string{"joinSorted"},
		Keymaps: map[string]map[string]string{
			"joinSorted": {"result": "sortedUpper"},
		},
	})
	b.AddActor("joinSorted", base.Pass{}, &graph.NodeOptions{
		Next: []string{"concatLeft"},
		Keymaps: map[string]map[string]string{
			"concatAll":  {"sortedUpper": "right", "sortedLower": ""},
			"concatLeft": {"sortedLower": "left", "sortedUpper": ""},
		},
	})
	b.AddActor("concatLeft", base.ArrayConcat{}, &graph.NodeOptions{
		Next: []string{"concatAll"},
		Keymaps: map[string]map[string]string{
			"concatAll": {"result": "left"},
		},
	})
	b.AddActor("concatAll", base.ArrayConcat{}, nil)
	b.AddActor("_entry", nil, &graph.NodeOptions{
		Next: []string{
			"rootTrue",
			"rootResultKey",
		},
		Keymaps: map[string]map[string]string{
			"root": {"values": "values"},
		},
	})
	b.SetEntry("_entry", nil)
	b.AddActor("_exit", nil, nil)
	b.SetExit("_exit", nil)
	b.SetAsyncBook(map[string][]string{"routeMapRouter": {"sort"}})
	return b.Build("challenge-quicksort")
}
