package ai

import (
	"context"

	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"
)

// AskUserQuestionsToolDef 返回向用户提问的 toolDef。参数是对象，questions 是问题数组，每项含 question，可以带 suggestions。
// AskUserQuestionsToolDef returns the toolDef that asks the user questions. The argument is an object. questions is an array of questions, each with question and optional suggestions.
//
// name 是 config，不是输入。name 为空时用节点名。
// name is config, not an input. An empty name uses the node name.
//
// 它不挂起图，只提供定义。挂起和收集回答由 AskUserQuestions 完成。
// It does not suspend the graph. It only provides the definition. AskUserQuestions suspends and collects the answer.
type AskUserQuestionsToolDef struct {
	Name string `json:"name,omitempty"`
}

func (node AskUserQuestionsToolDef) Perform(ctx context.Context, _ map[string]*objects.Value) (map[string]*objects.Value, error) {
	return namedToolDef(ctx, "AskUserQuestionsToolDef", node.Name, spec.ToolDef{
		Description: "Ask the user one or more questions and wait. The result text is the user's answer string. Each answer is expected as an object with question and answer.",
		InputSchema: jsonschema.Object("", map[string]jsonschema.Value{
			"questions": jsonschema.Array(
				"Questions to ask, in order",
				jsonschema.Object(
					"One question. suggestions are optional choices, not the answer.",
					map[string]jsonschema.Value{
						"question": jsonschema.String("The question to ask the user").Value(),
						"suggestions": jsonschema.Array(
							"Optional choices that may help the user answer",
							jsonschema.String("one suggested answer").Value(),
						).WithMinItems(1).Value(),
					},
				).WithRequired([]string{"question"}).WithAdditionalBool(false).Value(),
			).WithMinItems(1).Value(),
		}).WithRequired([]string{"questions"}).WithAdditionalBool(false).Value(),
	})
}

// AskUserQuestions 把 arguments 挂起给用户，恢复后把回答作为一段文本放进 parts。
// AskUserQuestions suspends arguments for the user and, on resume, returns the answer as one text part in parts.
//
// arguments 是 config 默认值。输入没有这个字段时用字段值；节点上也没写时失败。输入里出现这个字段就覆盖，显式空字符串也会覆盖。类型检查和业务检查都针对合并后的值。
// arguments is a config default. An omitted input uses that field, and the node fails when the field is also empty. An input that contains the field overrides it, including an explicit empty string. Type checks and business checks use the merged value.
//
// 挂起消息用 questions 放 arguments。恢复值放在 answers，responseHint.key 也是 answers。arguments 必须是字符串，answers 也必须是字符串。
// The suspend message puts arguments in questions. The resume value is answers, and responseHint.key is answers. arguments must be a string, and answers must also be a string.
//
// 可配合 AskUserQuestionsToolDef 使用。
// Can be used with AskUserQuestionsToolDef.
type AskUserQuestions struct {
	Arguments string `json:"arguments,omitempty"`
}

func (node AskUserQuestions) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	spirit := graph.GetSpirit(ctx)
	if spirit == nil {
		return nil, fmt.Errorf("node requires workflow runtime context")
	}
	if resume := spirit.ResumeValue(); resume != nil {
		answers, err := validation.RequireInputType[string](resume, "answers", "string")
		if err != nil {
			return nil, err
		}
		return map[string]*objects.Value{partsKey: objects.NewValue([]spec.Part{{
			Type:    spec.TextMessage,
			Content: answers,
		}})}, nil
	}
	if current := input["arguments"]; (current == nil || current.IsNil()) && node.Arguments == "" {
		return nil, fmt.Errorf("missing input %q", "arguments")
	}
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"arguments": objects.NewValue(node.Arguments),
	})
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, err
	}
	spirit.Suspend(map[string]*objects.Value{
		"questions": objects.NewValue(arguments),
		"responseHint": objects.NewValue(map[string]any{
			"key":         "answers",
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
		}),
	})
	return nil, nil
}
