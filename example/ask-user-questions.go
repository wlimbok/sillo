package example

import (
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/builtin/runtime"
	"github.com/wlimbok/sillo/graph"
)

func NewAskUserQuestionsComponentFactory() graph.ComponentFactory {
	return func() (*graph.Component, error) {
		return NewAskUserQuestionsComponent(), nil
	}
}

// NewAskUserQuestionsComponent 把 arguments 挂起给用户，恢复后把回答作为一段文本放进 parts。
// NewAskUserQuestionsComponent suspends arguments for the user and, on resume, returns the answer as one text part in parts.
//
// 挂起消息用 questions 放问题。恢复值放在 answers，responseHint.key 也是 answers。输入 arguments 必须是字符串，answers 也必须是字符串。调用方从 promise 的 result 读取 parts。
// The suspend message puts the questions in questions. The resume value is answers, and responseHint.key is answers. The arguments input must be a string, and answers must also be a string. Callers read parts from the promise result.
func NewAskUserQuestionsComponent() *graph.Component {
	const (
		entry       = "ask"
		checkArgs   = "checkArguments"
		hint        = "responseHint"
		suspend     = "suspend"
		checkReply  = "checkReply"
		partType    = "partType"
		part        = "part"
		emptyParts  = "emptyParts"
		partsAppend = "partsAppend"
		partsOut    = "parts"
		questions   = "questions"
		answers     = "answers"
	)
	return (&graph.Component{}).
		AddActor(entry, base.InputPick{Keys: []string{"arguments"}}, &graph.NodeOptions{
			Dock: true,
			Next: []string{checkArgs},
			Keymaps: map[string]map[string]string{
				checkArgs: {"arguments": "value"},
			},
		}).
		AddActor(checkArgs, base.RequireString{}, &graph.NodeOptions{
			Next: []string{suspend},
			Keymaps: map[string]map[string]string{
				suspend: {"result": questions},
			},
		}).
		AddActor(hint, base.Const{Value: map[string]any{
			"key":         answers,
			"type":        "json_string",
			"description": "The response must be a JSON string stored under the specified key",
			"schema": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"question": map[string]any{"type": "string"},
						"answer":   map[string]any{"type": "string"},
					},
				},
			},
		}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				suspend: {"value": "responseHint"},
			},
		}).
		AddActor(suspend, runtime.Suspend{}, &graph.NodeOptions{
			Next: []string{checkReply},
			Keymaps: map[string]map[string]string{
				checkReply: {answers: "value"},
			},
		}).
		AddActor(checkReply, base.RequireString{}, &graph.NodeOptions{
			Next: []string{part},
			Keymaps: map[string]map[string]string{
				part: {"result": "Content"},
			},
		}).
		AddActor(partType, base.Const{Value: spec.TextMessage}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				part: {"value": "Type"},
			},
		}).
		AddActor(part, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{partsAppend},
			Keymaps: map[string]map[string]string{
				partsAppend: {"result": "item"},
			},
		}).
		AddActor(emptyParts, base.Const{Value: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				partsAppend: {"value": "array"},
			},
		}).
		AddActor(partsAppend, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{partsOut},
			Keymaps: map[string]map[string]string{
				partsOut: {"result": "parts"},
			},
		}).
		AddActor(partsOut, base.Pass{}, nil).
		SetRoot(entry)
}
