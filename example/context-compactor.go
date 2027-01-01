package example

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/ai"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

func NewContextCompactorComponentFactory(llm spec.LLM, threshold, latest uint, prompt string) graph.ComponentFactory {
	return func() (*graph.Component, error) {
		return NewContextCompactorComponent(llm, threshold, latest, prompt)
	}
}

// NewContextCompactorComponent 构建上下文压缩组件；输入需要包含 messages。
func NewContextCompactorComponent(llm spec.LLM, threshold, latest uint, prompt string) (*graph.Component, error) {
	if llm == nil {
		return nil, fmt.Errorf("context compactor component requires LLM")
	}
	if threshold == 0 {
		threshold = 60
	}
	if latest == 0 {
		latest = 10
	}
	if latest >= threshold {
		return nil, fmt.Errorf("context compactor component latest must be less than threshold")
	}
	if prompt == "" {
		prompt = "Summarize the earlier conversation as an observer, and keep the important facts, decisions, and unfinished items needed for later reasoning."
	}
	const (
		entry                = "contextCompactor"
		messagesLength       = "messagesLength"
		thresholdValue       = "thresholdValue"
		shouldCompact        = "shouldCompact"
		shouldCompactOut     = "shouldCompactOut"
		instructionPredicate = "instructionPredicate"
		midScan              = "midScan"
		midScanOut           = "midScanOut"
		thresholdSkip        = "thresholdSkip"
		midSkip              = "midSkip"
		prefixEnd            = "prefixEnd"
		zeroValue            = "zeroValue"
		pinnedMessages       = "pinnedMessages"
		dialogueMessages     = "dialogueMessages"
		latestValue          = "latestValue"
		splitMessages        = "splitMessages"

		olderEmpty             = "olderEmpty"
		olderEmptyOut          = "olderEmptyOut"
		noOlderSkip            = "noOlderSkip"
		compactPrefix          = "compactPrefix"
		promptId               = "promptId"
		promptRole             = "promptRole"
		promptType             = "promptType"
		promptStatus           = "promptStatus"
		promptContent          = "promptContent"
		promptPart             = "promptPart"
		promptEmpty            = "promptEmpty"
		promptParts            = "promptParts"
		promptMessage          = "promptMessage"
		compactInput           = "compactInput"
		llmValue               = "compactionLLMValue"
		llmNode                = "compactionLLM"
		summaryEmpty           = "summaryEmpty"
		summaryNormalize       = "summaryNormalize"
		summaryWrap            = "summaryWrap"
		summaryMessages        = "summaryMessages"
		summaryCandidateWhere  = "summaryCandidateWhere"
		summaryScanNode        = "summaryScan"
		summaryScanOut         = "summaryScanOut"
		summaryContentPath     = "summaryContentPath"
		summaryContentFallback = "summaryContentFallback"
		summaryContentGet      = "summaryContentGet"
		summaryContentValue    = "summaryContent"
		noSummary              = "noSummary"
		summaryPrefix          = "summaryPrefix"
		summaryText            = "summaryText"
		summaryId              = "summaryId"
		summaryRole            = "summaryRole"
		summaryType            = "summaryType"
		summaryStatus          = "summaryStatus"
		summaryClass           = "summaryClass"
		summaryPart            = "summaryPart"
		emptyParts             = "emptyParts"
		summaryParts           = "summaryParts"
		summaryMessage         = "summaryMessage"
		withSummary            = "withSummary"
		compactedMessages      = "compactedMessages"
		compactedOutput        = "compactedOutput"
		trueValue              = "trueValue"
		falseValue             = "falseValue"
		emptyReason            = "emptyReason"
		thresholdReason        = "thresholdReason"
		midReason              = "midReason"
		noOlderReason          = "noOlderReason"
		noSummaryReason        = "noSummaryReason"
	)

	return (&graph.Component{}).
		AddActor(entry, base.InputPick{Keys: []string{"messages"}}, &graph.NodeOptions{
			Dock: true,
			Next: []string{messagesLength},
			Keymaps: map[string]map[string]string{
				dialogueMessages: {"messages": "array"},
				messagesLength:   {"messages": "value"},
				midSkip:          {"messages": "messages"},
				noOlderSkip:      {"messages": "messages"},
				noSummary:        {"messages": "messages"},
				pinnedMessages:   {"messages": "array"},
				prefixEnd:        {"messages": "messages"},
				thresholdSkip:    {"messages": "messages"},
			},
		}).
		AddActor(messagesLength, base.LengthOf{}, &graph.NodeOptions{
			Next: []string{shouldCompact},
			Keymaps: map[string]map[string]string{
				shouldCompact: {"result": "left"},
			},
		}).
		AddActor(thresholdValue, base.Const{Value: threshold}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				shouldCompact: {"value": "right"},
			},
		}).
		AddActor(shouldCompact, base.Logic{Operator: "gte"}, &graph.NodeOptions{
			Next: []string{shouldCompactOut},
			Keymaps: map[string]map[string]string{
				shouldCompactOut: {"result": "value"},
			},
		}).
		AddRouter(shouldCompactOut, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: prefixEnd, Payload: map[string]*objects.Value{}}},
			"false": {{Target: thresholdSkip, Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{prefixEnd, thresholdSkip}}).
		AddActor(thresholdSkip, base.Pass{}, nil).
		AddActor(midSkip, base.Pass{}, nil).
		AddGraphActor(prefixEnd, buildContextPrefixScanGraph, &graph.NodeOptions{
			Next: []string{
				pinnedMessages,
				dialogueMessages,
			},
			Keymaps: map[string]map[string]string{
				dialogueMessages: {"result": "start"},
				pinnedMessages:   {"result": "end"},
			},
		}).
		AddActor(zeroValue, base.Const{Value: 0}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				pinnedMessages: {"value": "start"},
			},
		}).
		AddActor(pinnedMessages, base.ArraySlice{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				compactPrefix: {"result": "left"},
				withSummary:   {"result": "array"},
			},
		}).
		AddActor(dialogueMessages, base.ArraySlice{}, &graph.NodeOptions{
			Next: []string{midScan},
			Keymaps: map[string]map[string]string{
				midScan:       {"result": "array"},
				splitMessages: {"result": "dialogue"},
			},
		}).
		AddGraphActor(instructionPredicate, buildContextMessageInstructionGraph, nil).
		AddActor(midScan, base.ArraySome{Predicate: instructionPredicate}, &graph.NodeOptions{
			Next: []string{midScanOut},
			Keymaps: map[string]map[string]string{
				midScanOut: {"result": "value"},
			},
		}).
		AddRouter(midScanOut, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: midSkip, Payload: map[string]*objects.Value{}}},
			"false": {{Target: splitMessages, Payload: map[string]*objects.Value{}}},
		}}, &graph.NodeOptions{Next: []string{midSkip, splitMessages}}).
		AddActor(latestValue, base.Const{Value: latest}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				splitMessages: {"value": "latest"},
			},
		}).
		AddGraphActor(splitMessages, buildContextSplitGraph, &graph.NodeOptions{
			Next: []string{olderEmpty},
			Keymaps: map[string]map[string]string{
				compactPrefix:     {"older": "right", "recent": ""},
				compactedMessages: {"recent": "right", "older": ""},
				olderEmpty:        {"older": "left"},
			},
		}).
		AddActor(olderEmpty, base.Logic{Operator: "empty"}, &graph.NodeOptions{
			Next: []string{olderEmptyOut},
			Keymaps: map[string]map[string]string{
				olderEmptyOut: {"result": "value"},
			},
		}).
		AddRouter(olderEmptyOut, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: noOlderSkip}},
			"false": {{Target: compactPrefix}},
		}}, &graph.NodeOptions{
			Next: []string{noOlderSkip, compactPrefix},
			Keymaps: map[string]map[string]string{
				compactPrefix: {"value": ""},
			},
		}).
		AddActor(noOlderSkip, base.Pass{}, nil).
		AddActor(compactPrefix, base.ArrayConcat{}, &graph.NodeOptions{
			Next: []string{compactInput},
			Keymaps: map[string]map[string]string{
				compactInput: {"result": "array"},
			},
		}).
		AddActor(promptId, base.UUID{}, &graph.NodeOptions{
			Next: []string{promptMessage},
			Keymaps: map[string]map[string]string{
				promptMessage: {"value": "id"},
			},
		}).
		AddActor(promptRole, base.Const{Value: spec.RoleUser}, &graph.NodeOptions{
			Next: []string{promptMessage},
			Keymaps: map[string]map[string]string{
				promptMessage: {"value": "role"},
			},
		}).
		AddActor(promptType, base.Const{Value: spec.TextMessage}, &graph.NodeOptions{
			Next: []string{promptPart},
			Keymaps: map[string]map[string]string{
				promptPart: {"value": "type"},
			},
		}).
		AddActor(promptStatus, base.Const{Value: spec.StatusCompleted}, &graph.NodeOptions{
			Next: []string{promptPart},
			Keymaps: map[string]map[string]string{
				promptPart: {"value": "status"},
			},
		}).
		AddActor(promptContent, base.Const{Value: prompt}, &graph.NodeOptions{
			Next: []string{promptPart},
			Keymaps: map[string]map[string]string{
				promptPart: {"value": "content"},
			},
		}).
		AddActor(promptPart, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{promptParts},
			Keymaps: map[string]map[string]string{
				promptParts: {"result": "value"},
			},
		}).
		AddActor(promptEmpty, base.Const{Value: []any{}}, &graph.NodeOptions{
			Next: []string{promptParts},
			Keymaps: map[string]map[string]string{
				promptParts: {"value": "array"},
			},
		}).
		AddActor(promptParts, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{promptMessage},
			Keymaps: map[string]map[string]string{
				promptMessage: {"result": "parts"},
			},
		}).
		AddActor(promptMessage, base.ObjectFrom{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				compactInput: {"result": "value"},
			},
		}).
		AddActor(compactInput, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{llmNode},
			Keymaps: map[string]map[string]string{
				llmNode: {"result": "messages"},
			},
		}).
		AddFuncResource(llmValue, func(context.Context, map[string]*objects.Value) (any, string, error) {
			return spec.LLMGetter(func() spec.LLM { return llm }), "llmKey", nil
		}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				llmNode: {"llmKey": "llmKey"},
			},
		}).
		AddActor(llmNode, ai.LLMCaller{}, &graph.NodeOptions{
			Next: []string{summaryNormalize},
			Keymaps: map[string]map[string]string{
				summaryNormalize: {"message": "message"},
			},
		}).
		AddGraphActor(summaryNormalize, buildContextSummaryMessageGraph, &graph.NodeOptions{
			Next: []string{summaryWrap},
			Keymaps: map[string]map[string]string{
				summaryWrap: {"result": "message"},
			},
		}).
		AddActor(summaryEmpty, base.Const{Value: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryWrap: {"value": "array"},
			},
		}).
		AddActor(summaryWrap, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{summaryMessages},
			Keymaps: map[string]map[string]string{
				summaryMessages: {"result": "array"},
			},
		}).
		AddActor(summaryMessages, base.ArrayReverse{}, &graph.NodeOptions{
			Next: []string{summaryScanNode},
			Keymaps: map[string]map[string]string{
				summaryScanNode: {"result": "array"},
			},
		}).
		AddActor(summaryCandidateWhere, base.Const{Value: map[string]any{"role": spec.RoleAssistant, "parts[0].type": spec.TextMessage, "parts[0].status": spec.StatusCompleted, "parts[0].class": spec.ClassDefault}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryScanNode: {"value": "where"},
			},
		}).
		AddActor(summaryScanNode, base.ArrayFindWhere{}, &graph.NodeOptions{
			Next: []string{summaryScanOut},
			Keymaps: map[string]map[string]string{
				summaryScanOut: {"found": "value"},
			},
		}).
		AddRouter(summaryScanOut, base.BoolRouter{Branches: map[string][]graph.Route{
			"true":  {{Target: summaryContentGet}},
			"false": {{Target: noSummary}},
		}}, &graph.NodeOptions{
			Next: []string{summaryContentGet, noSummary},
			Keymaps: map[string]map[string]string{
				summaryContentGet: {"result": "value", "value": "found"},
			},
		}).
		AddActor(summaryContentPath, base.Const{Value: "parts[0].content"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryContentGet: {"value": "path"},
			},
		}).
		AddActor(summaryContentFallback, base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryContentValue: {"value": "v1"},
			},
		}).
		AddActor(summaryContentGet, base.ValueGetPath{}, &graph.NodeOptions{
			Next: []string{summaryContentValue},
			Keymaps: map[string]map[string]string{
				summaryContentValue: {"result": "v0"},
			},
		}).
		AddActor(summaryContentValue, base.ValueOr{}, &graph.NodeOptions{
			Next: []string{summaryText},
			Keymaps: map[string]map[string]string{
				summaryText: {"result": "right"},
			},
		}).
		AddActor(noSummary, base.Pass{}, nil).
		AddActor(summaryPrefix, base.Const{Value: "Conversation summary:\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryText: {"value": "left"},
			},
		}).
		AddActor(summaryText, base.StringConcat{}, &graph.NodeOptions{
			Next: []string{summaryPart},
			Keymaps: map[string]map[string]string{
				summaryPart: {"result": "content"},
			},
		}).
		AddActor(summaryType, base.Const{Value: spec.TextMessage}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryPart: {"value": "type"},
			},
		}).
		AddActor(summaryStatus, base.Const{Value: spec.StatusCompleted}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryPart: {"value": "status"},
			},
		}).
		AddActor(summaryClass, base.Const{Value: spec.ClassDefault}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryPart: {"value": "class"},
			},
		}).
		AddActor(summaryPart, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{summaryParts},
			Keymaps: map[string]map[string]string{
				summaryParts: {"result": "value"},
			},
		}).
		AddActor(emptyParts, base.Const{Value: []any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryParts: {"value": "array"},
			},
		}).
		AddActor(summaryParts, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{summaryMessage},
			Keymaps: map[string]map[string]string{
				summaryMessage: {"result": "parts"},
			},
		}).
		AddActor(summaryId, base.UUID{}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryMessage: {"value": "id"},
			},
		}).
		AddActor(summaryRole, base.Const{Value: spec.RoleUser}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				summaryMessage: {"value": "role"},
			},
		}).
		AddActor(summaryMessage, ai.MessageFromFields{}, &graph.NodeOptions{
			Next: []string{withSummary},
			Keymaps: map[string]map[string]string{
				withSummary: {"message": "value"},
			},
		}).
		AddActor(withSummary, base.ArrayAppendItem{}, &graph.NodeOptions{
			Next: []string{compactedMessages},
			Keymaps: map[string]map[string]string{
				compactedMessages: {"result": "left"},
			},
		}).
		AddActor(compactedMessages, base.ArrayConcat{}, &graph.NodeOptions{
			Next: []string{compactedOutput},
			Keymaps: map[string]map[string]string{
				compactedOutput: {"result": "messages"},
			},
		}).
		AddActor(compactedOutput, base.Pass{}, nil).
		AddActor(trueValue, base.Const{Value: true}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				compactedOutput: {"value": "compacted"},
			},
		}).
		AddActor(falseValue, base.Const{Value: false}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				midSkip:       {"value": "compacted"},
				noOlderSkip:   {"value": "compacted"},
				noSummary:     {"value": "compacted"},
				thresholdSkip: {"value": "compacted"},
			},
		}).
		AddActor(emptyReason, base.Const{Value: ""}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				compactedOutput: {"value": "reason"},
			},
		}).
		AddActor(thresholdReason, base.Const{Value: "below threshold"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				thresholdSkip: {"value": "reason"},
			},
		}).
		AddActor(midReason, base.Const{Value: "system/developer message appears after conversation start"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				midSkip: {"value": "reason"},
			},
		}).
		AddActor(noOlderReason, base.Const{Value: "no older messages to compact"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				noOlderSkip: {"value": "reason"},
			},
		}).
		AddActor(noSummaryReason, base.Const{Value: "compactor produced no completed summary"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				noSummary: {"value": "reason"},
			},
		}).
		SetRoot(entry), nil
}

func buildContextMessageInstructionGraph() (*graph.Graph, error) {
	const (
		systemWhere    = "systemWhere"
		developerWhere = "developerWhere"
		isSystem       = "isSystem"
		isDeveloper    = "isDeveloper"
		result         = "result"
	)

	return (&graph.Builder{}).
		AddActor(systemWhere, base.Const{Value: map[string]any{"role": spec.RoleSystem}}, &graph.NodeOptions{
			Next: []string{isSystem},
			Keymaps: map[string]map[string]string{
				isSystem: {"value": "where"},
			},
		}).
		AddActor(developerWhere, base.Const{Value: map[string]any{"role": spec.RoleDeveloper}}, &graph.NodeOptions{
			Next: []string{isDeveloper},
			Keymaps: map[string]map[string]string{
				isDeveloper: {"value": "where"},
			},
		}).
		AddActor(isSystem, base.ValueMatchesWhere{}, &graph.NodeOptions{
			Next: []string{result},
			Keymaps: map[string]map[string]string{
				result: {"result": "left"},
			},
		}).
		AddActor(isDeveloper, base.ValueMatchesWhere{}, &graph.NodeOptions{
			Next: []string{result},
			Keymaps: map[string]map[string]string{
				result: {"result": "right"},
			},
		}).
		AddActor(result, base.Logic{Operator: "or"}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{
				systemWhere,
				developerWhere,
				isSystem,
				isDeveloper,
			},
			Keymaps: map[string]map[string]string{
				isDeveloper: {"message": "value", "item": "value"},
				isSystem:    {"message": "value", "item": "value"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(result, nil).
		Build()
}

func buildContextRecordStartGraph() (*graph.Graph, error) {
	const (
		gt         = "gt"
		lte        = "lte"
		ok         = "ok"
		selectNode = "select"
	)

	return (&graph.Builder{}).
		AddActor(gt, base.Logic{Operator: "gt"}, &graph.NodeOptions{
			Next: []string{ok},
			Keymaps: map[string]map[string]string{
				ok: {"result": "left"},
			},
		}).
		AddActor(lte, base.Logic{Operator: "lte"}, &graph.NodeOptions{
			Next: []string{ok},
			Keymaps: map[string]map[string]string{
				ok: {"result": "right"},
			},
		}).
		AddActor(ok, base.Logic{Operator: "and"}, &graph.NodeOptions{
			Next: []string{selectNode},
			Keymaps: map[string]map[string]string{
				selectNode: {"result": "condition"},
			},
		}).
		AddActor(selectNode, base.Select{}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{
				gt,
				lte,
			},
			Keymaps: map[string]map[string]string{
				gt:         {"index": "left", "start": "right"},
				lte:        {"index": "left", "target": "right"},
				selectNode: {"index": "whenTrue", "start": "whenFalse"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(selectNode, nil).
		Build()
}

func buildContextMessageNonInstructionGraph() (*graph.Graph, error) {
	const (
		instructionNode    = "instruction"
		nonInstructionNode = "nonInstruction"
	)

	return (&graph.Builder{}).
		AddGraphActor(instructionNode, buildContextMessageInstructionGraph, &graph.NodeOptions{
			Next: []string{nonInstructionNode},
			Keymaps: map[string]map[string]string{
				nonInstructionNode: {"result": "left"},
			},
		}).
		AddActor(nonInstructionNode, base.Logic{Operator: "not"}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{instructionNode},
			Keymaps: map[string]map[string]string{
				instructionNode: {"message": "message", "item": "item"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(nonInstructionNode, nil).
		Build()
}

func buildContextPrefixScanGraph() (*graph.Graph, error) {
	const (
		length             = "length"
		nonInstructionNode = "nonInstruction"
		find               = "find"
		output             = "output"
	)

	return (&graph.Builder{}).
		AddActor(length, base.LengthOf{}, &graph.NodeOptions{
			Next: []string{output},
			Keymaps: map[string]map[string]string{
				output: {"result": "whenFalse"},
			},
		}).
		AddGraphActor(nonInstructionNode, buildContextMessageNonInstructionGraph, nil).
		AddActor(find, base.ArrayFind{Predicate: nonInstructionNode}, &graph.NodeOptions{
			Next: []string{output},
			Keymaps: map[string]map[string]string{
				output: {"found": "condition", "index": "whenTrue"},
			},
		}).
		AddActor(output, base.Select{}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{
				length,
				find,
			},
			Keymaps: map[string]map[string]string{
				find:   {"messages": "array"},
				length: {"messages": "value"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(output, nil).
		Build()
}

func buildContextSplitGraph() (*graph.Graph, error) {
	const (
		zeroStart   = "zeroStart"
		falseValue  = "falseValue"
		emptyObject = "emptyObject"
		length      = "length"
		target      = "target"
		initial     = "initial"
		reducer     = "reducer"
		scan        = "scan"
		stateKeys   = "stateKeys"
		startValue  = "startValue"
		split       = "split"
		output      = "output"
	)

	return (&graph.Builder{}).
		AddActor(zeroStart, base.Const{Value: 0}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				initial: {"value": "start"},
			},
		}).
		AddActor(falseValue, base.Const{Value: false}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				initial: {"value": "done"},
			},
		}).
		AddActor(emptyObject, base.Const{Value: map[string]any{}}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				initial: {"value": "pending"},
			},
		}).
		AddActor(length, base.LengthOf{}, &graph.NodeOptions{
			Next: []string{target},
			Keymaps: map[string]map[string]string{
				target: {"result": "left"},
			},
		}).
		AddActor(target, base.Calculate{Operator: "sub"}, &graph.NodeOptions{
			Next: []string{initial},
			Keymaps: map[string]map[string]string{
				initial: {"result": "target"},
			},
		}).
		AddActor(initial, base.ObjectFrom{}, &graph.NodeOptions{
			Next: []string{scan},
			Keymaps: map[string]map[string]string{
				scan: {"result": "initial"},
			},
		}).
		AddGraphActor(reducer, buildContextSplitReducerGraph, nil).
		AddActor(scan, base.ArrayReduce{Reducer: reducer}, &graph.NodeOptions{
			Next: []string{startValue},
			Keymaps: map[string]map[string]string{
				startValue: {"result": "value"},
			},
		}).
		AddActor(stateKeys, base.Const{Value: "start"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				startValue: {"value": "path"},
			},
		}).
		AddActor(startValue, base.ValueGetPath{}, &graph.NodeOptions{
			Next: []string{split},
			Keymaps: map[string]map[string]string{
				split: {"result": "index"},
			},
		}).
		AddActor(split, base.ArraySplit{}, &graph.NodeOptions{
			Next: []string{output},
			Keymaps: map[string]map[string]string{
				output: {"left": "older", "right": "recent"},
			},
		}).
		AddGraphActor(output, buildContextSplitBoundaryGraph, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"dialogue", "latest"}}, &graph.NodeOptions{
			Next: []string{
				zeroStart,
				falseValue,
				emptyObject,
				length,
				stateKeys,
				output,
			},
			Keymaps: map[string]map[string]string{
				length: {"dialogue": "value"},
				scan:   {"dialogue": "array"},
				split:  {"dialogue": "array"},
				target: {"latest": "right"},
				output: {"dialogue": "messages"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(output, nil).
		Build()
}

func buildContextSplitReducerGraph() (*graph.Graph, error) {
	const (
		stateKeys       = "stateKeys"
		statePick       = "statePick"
		stateFields     = "stateFields"
		doneNot         = "doneNot"
		toolCallIDPath  = "toolCallIDPath"
		toolCallIDValue = "toolCallIDValue"
		emptyID         = "emptyID"
		idValue         = "idValue"
		idEmpty         = "idEmpty"
		idNotEmpty      = "idNotEmpty"
		one             = "one"
		nextIndex       = "nextIndex"
		trueValue       = "trueValue"
		falseValue      = "falseValue"
		toolCallWhere   = "toolCallWhere"
		toolWhere       = "toolWhere"
		userWhere       = "userWhere"
		completedWhere  = "completedWhere"
		isToolCall      = "isToolCall"
		isTool          = "isTool"
		isUser          = "isUser"
		isCompleted     = "isCompleted"
		pendingEmpty    = "pendingEmpty"
		indexInTarget   = "indexInTarget"
		callOK          = "callOK"
		pendingOpen     = "pendingOpen"
		resultOK        = "resultOK"
		deletePending   = "deletePending"
		afterEmpty      = "afterEmpty"
		afterNotEmpty   = "afterNotEmpty"
		resultComplete  = "resultComplete"
		resultPartial   = "resultPartial"
		userOK          = "userOK"
		completedOK     = "completedOK"
		setPending      = "setPending"
		callFields      = "callFields"
		callState       = "callState"
		partialFields   = "partialFields"
		partialState    = "partialState"
		nextStartOK     = "nextStartOK"
		completeStart   = "completeStart"
		completeFields  = "completeFields"
		completeState   = "completeState"
		userStartOK     = "userStartOK"
		userStart       = "userStart"
		userFields      = "userFields"
		userState       = "userState"
		completedStart  = "completedStart"
		completedFields = "completedFields"
		completedState  = "completedState"
		selectCompleted = "selectCompleted"
		selectUser      = "selectUser"
		selectPartial   = "selectPartial"
		selectComplete  = "selectComplete"
		selectCall      = "selectCall"
		selectDone      = "selectDone"
		output          = "output"
	)

	return (&graph.Builder{}).
		AddActor(stateKeys, base.Const{Value: []string{"start", "target", "done", "pending"}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{statePick: {"value": "keys"}}}).
		AddActor(statePick, base.ObjectPickFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{stateFields: {"result": "object"}}}).
		AddActor(stateFields, base.ObjectExpand{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			nextStartOK:    {"start": "min", "target": "max"},
			completeStart:  {"start": "whenFalse"},
			userStartOK:    {"start": "min", "target": "max"},
			userStart:      {"start": "whenFalse"},
			completedStart: {"start": "whenFalse"},
			indexInTarget:  {"target": "right"},
			doneNot:        {"done": "left"},
			selectDone:     {"done": "condition"},
			deletePending:  {"pending": "object"},
			pendingEmpty:   {"pending": "left"},
			setPending:     {"pending": "object"},
		}}).
		AddActor(toolCallIDPath, base.Const{Value: "parts[0].toolCall.id"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{toolCallIDValue: {"value": "path"}}}).
		AddActor(toolCallIDValue, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{idValue: {"result": "v0"}}}).
		AddActor(doneNot, base.Logic{Operator: "not"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			callOK:      {"result": "active"},
			completedOK: {"result": "active"},
			resultOK:    {"result": "active"},
			userOK:      {"result": "active"},
		}}).
		AddActor(emptyID, base.Const{Value: ""}, &graph.NodeOptions{Keymaps: map[string]map[string]string{idValue: {"value": "v1"}}}).
		AddActor(idValue, base.ValueOr{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			deletePending: {"result": "key"},
			idEmpty:       {"result": "left"},
			setPending:    {"result": "key"},
		}}).
		AddActor(idEmpty, base.Logic{Operator: "empty"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{idNotEmpty: {"result": "left"}}}).
		AddActor(idNotEmpty, base.Logic{Operator: "not"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			callOK:   {"result": "hasID"},
			resultOK: {"result": "hasID"},
		}}).
		AddActor(one, base.Const{Value: 1}, &graph.NodeOptions{Keymaps: map[string]map[string]string{nextIndex: {"value": "right"}}}).
		AddActor(nextIndex, base.Calculate{Operator: "add"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			nextStartOK:    {"result": "value"},
			completeStart:  {"result": "whenTrue"},
			completedStart: {"result": "whenTrue"},
		}}).
		AddActor(trueValue, base.Const{Value: true}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			completeFields: {"value": "done"},
			nextStartOK:    {"value": "maxInclusive"},
			setPending:     {"value": "value"},
			userStartOK:    {"value": "maxInclusive"},
		}}).
		AddActor(falseValue, base.Const{Value: false}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			nextStartOK: {"value": "minInclusive"},
			userStartOK: {"value": "minInclusive"},
		}}).
		AddActor(toolCallWhere, base.Const{Value: map[string]any{"role": spec.RoleAssistant, "parts[0].type": spec.ToolCallMessage}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{isToolCall: {"value": "where"}}}).
		AddActor(toolWhere, base.Const{Value: map[string]any{"role": spec.RoleTool}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{isTool: {"value": "where"}}}).
		AddActor(userWhere, base.Const{Value: map[string]any{"role": spec.RoleUser}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{isUser: {"value": "where"}}}).
		AddActor(completedWhere, base.Const{Value: map[string]any{"role": spec.RoleAssistant, "parts[0].status": spec.StatusCompleted}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{isCompleted: {"value": "where"}}}).
		AddActor(isToolCall, base.ValueMatchesWhere{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{callOK: {"result": "toolCall"}}}).
		AddActor(isTool, base.ValueMatchesWhere{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{resultOK: {"result": "tool"}}}).
		AddActor(isUser, base.ValueMatchesWhere{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{userOK: {"result": "user"}}}).
		AddActor(isCompleted, base.ValueMatchesWhere{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{completedOK: {"result": "completed"}}}).
		AddActor(pendingEmpty, base.Logic{Operator: "empty"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			completedOK: {"result": "pendingEmpty"},
			pendingOpen: {"result": "left"},
			userOK:      {"result": "pendingEmpty"},
		}}).
		AddActor(indexInTarget, base.Logic{Operator: "lte"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{callOK: {"result": "inTarget"}}}).
		AddActor(callOK, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectCall: {"result": "condition"}}}).
		AddActor(pendingOpen, base.Logic{Operator: "not"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{resultOK: {"result": "pendingOpen"}}}).
		AddActor(resultOK, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			resultComplete: {"result": "resultOK"},
			resultPartial:  {"result": "resultOK"},
		}}).
		AddActor(deletePending, base.ObjectDeleteField{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			afterEmpty:     {"result": "left"},
			completeFields: {"result": "pending"},
			partialFields:  {"result": "pending"},
		}}).
		AddActor(afterEmpty, base.Logic{Operator: "empty"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			afterNotEmpty:  {"result": "left"},
			resultComplete: {"result": "right"},
		}}).
		AddActor(afterNotEmpty, base.Logic{Operator: "not"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{resultPartial: {"result": "right"}}}).
		AddActor(resultComplete, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectComplete: {"result": "condition"}}}).
		AddActor(resultPartial, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectPartial: {"result": "condition"}}}).
		AddActor(userOK, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectUser: {"result": "condition"}}}).
		AddActor(completedOK, base.All{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectCompleted: {"result": "condition"}}}).
		AddActor(setPending, base.ObjectSetField{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{callFields: {"result": "pending"}}}).
		AddActor(callFields, base.ObjectFrom{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{callState: {"result": "fields"}}}).
		AddActor(callState, base.ObjectSetFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectCall: {"result": "whenTrue"}}}).
		AddActor(partialFields, base.ObjectFrom{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{partialState: {"result": "fields"}}}).
		AddActor(partialState, base.ObjectSetFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectPartial: {"result": "whenTrue"}}}).
		AddActor(nextStartOK, base.Between{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{
			completeStart:  {"result": "condition"},
			completedStart: {"result": "condition"},
		}}).
		AddActor(completeStart, base.Select{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{completeFields: {"result": "start"}}}).
		AddActor(completeFields, base.ObjectFrom{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{completeState: {"result": "fields"}}}).
		AddActor(completeState, base.ObjectSetFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectComplete: {"result": "whenTrue"}}}).
		AddActor(userStartOK, base.Between{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{userStart: {"result": "condition"}}}).
		AddActor(userStart, base.Select{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{userFields: {"result": "start"}}}).
		AddActor(userFields, base.ObjectFrom{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{userState: {"result": "fields"}}}).
		AddActor(userState, base.ObjectSetFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectUser: {"result": "whenTrue"}}}).
		AddActor(completedStart, base.Select{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{completedFields: {"result": "start"}}}).
		AddActor(completedFields, base.ObjectFrom{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{completedState: {"result": "fields"}}}).
		AddActor(completedState, base.ObjectSetFields{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectCompleted: {"result": "whenTrue"}}}).
		AddActor(selectCompleted, base.Select{}, &graph.NodeOptions{
			Next:    []string{selectUser},
			Keymaps: map[string]map[string]string{selectUser: {"result": "whenFalse"}},
		}).
		AddActor(selectUser, base.Select{}, &graph.NodeOptions{
			Next:    []string{selectPartial},
			Keymaps: map[string]map[string]string{selectPartial: {"result": "whenFalse"}},
		}).
		AddActor(selectPartial, base.Select{}, &graph.NodeOptions{
			Next:    []string{selectComplete},
			Keymaps: map[string]map[string]string{selectComplete: {"result": "whenFalse"}},
		}).
		AddActor(selectComplete, base.Select{}, &graph.NodeOptions{
			Next:    []string{selectCall},
			Keymaps: map[string]map[string]string{selectCall: {"result": "whenFalse"}},
		}).
		AddActor(selectCall, base.Select{}, &graph.NodeOptions{
			Next:    []string{selectDone},
			Keymaps: map[string]map[string]string{selectDone: {"result": "whenFalse"}},
		}).
		AddActor(selectDone, base.Select{}, &graph.NodeOptions{Next: []string{output}, Keymaps: map[string]map[string]string{output: {"result": "result"}}}).
		AddActor(output, base.Pass{}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"state", "item", "index"}}, &graph.NodeOptions{
			Next: []string{
				stateKeys,
				statePick,
				stateFields,
				toolCallIDPath,
				emptyID,
				one,
				trueValue,
				falseValue,
				toolCallWhere,
				toolWhere,
				userWhere,
				completedWhere,
				toolCallIDValue,
				isToolCall,
				isTool,
				isUser,
				isCompleted,
				selectCompleted,
			},
			Keymaps: map[string]map[string]string{
				callFields:      {"index": "start"},
				callState:       {"state": "object"},
				completeState:   {"state": "object"},
				completedStart:  {"index": "whenFalse"},
				completedState:  {"state": "object"},
				indexInTarget:   {"index": "left"},
				isCompleted:     {"item": "value"},
				isTool:          {"item": "value"},
				isToolCall:      {"item": "value"},
				isUser:          {"item": "value"},
				nextIndex:       {"index": "left"},
				partialState:    {"state": "object"},
				selectCompleted: {"state": "whenFalse"},
				selectDone:      {"state": "whenTrue"},
				statePick:       {"state": "object"},
				deletePending:   {"state": "object"},
				setPending:      {"state": "object"},
				toolCallIDValue: {"item": "value"},
				userStart:       {"index": "whenTrue"},
				userStartOK:     {"index": "value"},
				userState:       {"state": "object"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(output, nil).
		Build()
}

func buildContextSummaryMessageGraph() (*graph.Graph, error) {
	const (
		partsPath      = "partsPath"
		partsValue     = "partsValue"
		filterText     = "filterText"
		filteredParts  = "filteredParts"
		mapContent     = "mapContent"
		contents       = "contents"
		joinContent    = "joinContent"
		completed      = "completed"
		assistantWhere = "assistantWhere"
		assistantMatch = "assistantMatch"
		validRole      = "validRole"
		textEmpty      = "textEmpty"
		hasText        = "hasText"
		valid          = "valid"
		summaryType    = "summaryType"
		summaryClass   = "summaryClass"
		summaryStatus  = "summaryStatus"
		summaryPart    = "summaryPart"
		emptyParts     = "emptyParts"
		parts          = "parts"
		idPath         = "idPath"
		idValue        = "idValue"
		role           = "role"
		message        = "message"
		emptyMessage   = "emptyMessage"
		selectMessage  = "selectMessage"
	)

	return (&graph.Builder{}).
		AddActor(partsPath, base.Const{Value: "parts"}, &graph.NodeOptions{Next: []string{partsValue}, Keymaps: map[string]map[string]string{partsValue: {"value": "path"}}}).
		AddActor(partsValue, base.ValueGetPath{}, &graph.NodeOptions{
			Next: []string{filteredParts, completed},
			Keymaps: map[string]map[string]string{
				filteredParts: {"result": "array"},
				completed:     {"result": "array"},
			},
		}).
		AddGraphActor(filterText, buildContextSummaryTextPartPredicateGraph, nil).
		AddActor(filteredParts, base.ArrayFilter{Predicate: filterText}, &graph.NodeOptions{Next: []string{contents}, Keymaps: map[string]map[string]string{contents: {"result": "array"}}}).
		AddGraphActor(mapContent, buildContextSummaryPartContentGraph, nil).
		AddActor(contents, base.ArrayMap{Mapper: mapContent}, &graph.NodeOptions{Next: []string{joinContent}, Keymaps: map[string]map[string]string{joinContent: {"result": "values"}}}).
		AddActor(joinContent, base.StringJoin{}, &graph.NodeOptions{Next: []string{textEmpty, summaryPart}, Keymaps: map[string]map[string]string{
			textEmpty:   {"result": "left"},
			summaryPart: {"result": "content"},
		}}).
		AddActor(completed, base.ArrayEveryWhere{Where: map[string]any{"status": spec.StatusCompleted}}, &graph.NodeOptions{Next: []string{validRole}, Keymaps: map[string]map[string]string{validRole: {"result": "right"}}}).
		AddActor(assistantWhere, base.Const{Value: map[string]any{"role": spec.RoleAssistant}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{assistantMatch: {"value": "where"}}}).
		AddActor(assistantMatch, base.ValueMatchesWhere{}, &graph.NodeOptions{Next: []string{validRole}, Keymaps: map[string]map[string]string{validRole: {"result": "left"}}}).
		AddActor(validRole, base.Logic{Operator: "and"}, &graph.NodeOptions{Next: []string{valid}, Keymaps: map[string]map[string]string{valid: {"result": "left"}}}).
		AddActor(textEmpty, base.Logic{Operator: "empty"}, &graph.NodeOptions{Next: []string{hasText}, Keymaps: map[string]map[string]string{hasText: {"result": "left"}}}).
		AddActor(hasText, base.Logic{Operator: "not"}, &graph.NodeOptions{Next: []string{valid}, Keymaps: map[string]map[string]string{valid: {"result": "right"}}}).
		AddActor(valid, base.Logic{Operator: "and"}, &graph.NodeOptions{Next: []string{selectMessage}, Keymaps: map[string]map[string]string{selectMessage: {"result": "condition"}}}).
		AddActor(summaryType, base.Const{Value: spec.TextMessage}, &graph.NodeOptions{Keymaps: map[string]map[string]string{summaryPart: {"value": "type"}}}).
		AddActor(summaryClass, base.Const{Value: spec.ClassDefault}, &graph.NodeOptions{Keymaps: map[string]map[string]string{summaryPart: {"value": "class"}}}).
		AddActor(summaryStatus, base.Const{Value: spec.StatusCompleted}, &graph.NodeOptions{Keymaps: map[string]map[string]string{summaryPart: {"value": "status"}}}).
		AddActor(summaryPart, base.ObjectFrom{}, &graph.NodeOptions{Next: []string{parts}, Keymaps: map[string]map[string]string{parts: {"result": "value"}}}).
		AddActor(emptyParts, base.Const{Value: []any{}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{parts: {"value": "array"}}}).
		AddActor(parts, base.ArrayAppendItem{}, &graph.NodeOptions{Next: []string{message}, Keymaps: map[string]map[string]string{message: {"result": "parts"}}}).
		AddActor(idPath, base.Const{Value: "id"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{idValue: {"value": "path"}}}).
		AddActor(idValue, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{message: {"result": "id"}}}).
		AddActor(role, base.Const{Value: spec.RoleAssistant}, &graph.NodeOptions{Keymaps: map[string]map[string]string{message: {"value": "role"}}}).
		AddActor(message, ai.MessageFromFields{}, &graph.NodeOptions{Next: []string{selectMessage}, Keymaps: map[string]map[string]string{selectMessage: {"message": "whenTrue"}}}).
		AddActor(emptyMessage, base.Const{Value: spec.Message{}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectMessage: {"value": "whenFalse"}}}).
		AddActor(selectMessage, base.Select{}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"message"}}, &graph.NodeOptions{
			Next: []string{partsPath, assistantWhere, assistantMatch, idPath, idValue, role, summaryType, summaryClass, summaryStatus, emptyParts, emptyMessage},
			Keymaps: map[string]map[string]string{
				partsValue:     {"message": "value"},
				assistantMatch: {"message": "value"},
				idValue:        {"message": "value"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(selectMessage, nil).
		Build()
}

func buildContextSummaryTextPartPredicateGraph() (*graph.Graph, error) {
	const (
		textWhere  = "textWhere"
		emptyWhere = "emptyWhere"
		textMatch  = "textMatch"
		emptyMatch = "emptyMatch"
		result     = "result"
	)

	return (&graph.Builder{}).
		AddActor(textWhere, base.Const{Value: map[string]any{"type": spec.TextMessage, "class": spec.ClassDefault, "status": spec.StatusCompleted}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{textMatch: {"value": "where"}}}).
		AddActor(emptyWhere, base.Const{Value: map[string]any{"type": "", "class": spec.ClassDefault, "status": spec.StatusCompleted}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{emptyMatch: {"value": "where"}}}).
		AddActor(textMatch, base.ValueMatchesWhere{}, &graph.NodeOptions{Next: []string{result}, Keymaps: map[string]map[string]string{result: {"result": "left"}}}).
		AddActor(emptyMatch, base.ValueMatchesWhere{}, &graph.NodeOptions{Next: []string{result}, Keymaps: map[string]map[string]string{result: {"result": "right"}}}).
		AddActor(result, base.Logic{Operator: "or"}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{
			Next: []string{textWhere, emptyWhere, textMatch, emptyMatch},
			Keymaps: map[string]map[string]string{
				textMatch:  {"item": "value"},
				emptyMatch: {"item": "value"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(result, nil).
		Build()
}

func buildContextSummaryPartContentGraph() (*graph.Graph, error) {
	const (
		path   = "path"
		result = "result"
	)

	return (&graph.Builder{}).
		AddActor(path, base.Const{Value: "content"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{result: {"value": "path"}}}).
		AddActor(result, base.ValueGetPath{}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{Next: []string{path, result}, Keymaps: map[string]map[string]string{result: {"item": "value"}}}).
		SetEntry("_entry", nil).
		SetExit(result, nil).
		Build()
}

func buildContextSplitBoundaryGraph() (*graph.Graph, error) {
	const (
		length          = "length"
		initial         = "initial"
		splitCopy       = "splitCopy"
		initialBoundary = "initialBoundary"
		messageReducer  = "messageReducer"
		scan            = "scan"
		pendingValue    = "pendingValue"
		pendingValues   = "pendingValues"
		boundaryValue   = "boundaryValue"
		minReducer      = "minReducer"
		minPending      = "minPending"
		split           = "split"
		output          = "output"
	)

	return (&graph.Builder{}).
		AddActor(length, base.LengthOf{}, &graph.NodeOptions{Next: []string{initial, splitCopy}, Keymaps: map[string]map[string]string{initial: {"result": "value"}, splitCopy: {"result": "value"}}}).
		AddActor(initial, base.ObjectSetField{Object: map[string]any{"pending": map[string]any{}}, Key: "split"}, &graph.NodeOptions{Next: []string{initialBoundary}, Keymaps: map[string]map[string]string{initialBoundary: {"result": "object"}}}).
		AddActor(splitCopy, base.Pass{}, &graph.NodeOptions{Next: []string{initialBoundary}, Keymaps: map[string]map[string]string{initialBoundary: {"result": "value"}}}).
		AddActor(initialBoundary, base.ObjectSetField{Key: "boundary"}, &graph.NodeOptions{Next: []string{scan}, Keymaps: map[string]map[string]string{scan: {"result": "initial"}}}).
		AddGraphActor(messageReducer, buildContextSplitBoundaryMessageReducerGraph, nil).
		AddActor(scan, base.ArrayReduce{Reducer: messageReducer}, &graph.NodeOptions{Next: []string{pendingValue, boundaryValue}, Keymaps: map[string]map[string]string{
			pendingValue:  {"result": "value"},
			boundaryValue: {"result": "value"},
		}}).
		AddActor(pendingValue, base.ValueGetPath{Path: "pending"}, &graph.NodeOptions{Next: []string{pendingValues}, Keymaps: map[string]map[string]string{pendingValues: {"result": "object"}}}).
		AddActor(pendingValues, base.ObjectGetValues{}, &graph.NodeOptions{Next: []string{minPending}, Keymaps: map[string]map[string]string{minPending: {"result": "array"}}}).
		AddActor(boundaryValue, base.ValueGetPath{Path: "boundary"}, &graph.NodeOptions{Next: []string{minPending}, Keymaps: map[string]map[string]string{minPending: {"result": "initial"}}}).
		AddGraphActor(minReducer, buildContextSplitBoundaryMinimumReducerGraph, nil).
		AddActor(minPending, base.ArrayReduce{Reducer: minReducer}, &graph.NodeOptions{Next: []string{split}, Keymaps: map[string]map[string]string{split: {"result": "index"}}}).
		AddActor(split, base.ArraySplit{}, &graph.NodeOptions{Next: []string{output}, Keymaps: map[string]map[string]string{output: {"left": "older", "right": "recent"}}}).
		AddActor(output, base.Pass{}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"messages", "older"}}, &graph.NodeOptions{
			Next: []string{length, scan},
			Keymaps: map[string]map[string]string{
				length: {"older": "value"},
				scan:   {"messages": "array"},
				split:  {"messages": "array"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(output, nil).
		Build()
}

func buildContextSplitBoundaryMessageReducerGraph() (*graph.Graph, error) {
	const (
		stateSplitPath    = "stateSplitPath"
		stateSplit        = "stateSplit"
		stateBoundaryPath = "stateBoundaryPath"
		stateBoundary     = "stateBoundary"
		statePendingPath  = "statePendingPath"
		statePending      = "statePending"
		partsPath         = "partsPath"
		parts             = "parts"
		complete          = "complete"
		assistantWhere    = "assistantWhere"
		assistant         = "assistant"
		toolWhere         = "toolWhere"
		tool              = "tool"
		beforeSplit       = "beforeSplit"
		addCondition      = "addCondition"
		removeRole        = "removeRole"
		removeCondition   = "removeCondition"
		notComplete       = "notComplete"
		moveBoundary      = "moveBoundary"
		newBoundary       = "newBoundary"
		callWhere         = "callWhere"
		callParts         = "callParts"
		emptyArray        = "emptyArray"
		selectedCalls     = "selectedCalls"
		callInitial       = "callInitial"
		callReduce        = "callReduce"
		resultParts       = "resultParts"
		selectedResults   = "selectedResults"
		resultReduce      = "resultReduce"
		resultPending     = "resultPending"
		state             = "state"
		output            = "output"
	)

	return (&graph.Builder{}).
		AddActor(stateSplitPath, base.Const{Value: "split"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{stateSplit: {"value": "path"}}}).
		AddActor(stateSplit, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{beforeSplit: {"result": "right"}, state: {"result": "split"}}}).
		AddActor(stateBoundaryPath, base.Const{Value: "boundary"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{stateBoundary: {"value": "path"}}}).
		AddActor(stateBoundary, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{moveBoundary: {"result": "right"}, newBoundary: {"result": "whenFalse"}, state: {"result": "boundary"}}}).
		AddActor(statePendingPath, base.Const{Value: "pending"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{statePending: {"value": "path"}}}).
		AddActor(statePending, base.ValueGetPath{}, &graph.NodeOptions{Next: []string{callInitial}, Keymaps: map[string]map[string]string{callInitial: {"result": "pending"}}}).
		AddActor(partsPath, base.Const{Value: "parts"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{parts: {"value": "path"}}}).
		AddActor(parts, base.ValueGetPath{}, &graph.NodeOptions{Next: []string{complete, callParts, selectedResults}, Keymaps: map[string]map[string]string{
			complete:        {"result": "array"},
			callParts:       {"result": "array"},
			selectedResults: {"result": "whenTrue"},
		}}).
		AddActor(complete, base.ArrayEveryWhere{Where: map[string]any{"status": spec.StatusCompleted}}, &graph.NodeOptions{Next: []string{removeCondition, notComplete}, Keymaps: map[string]map[string]string{
			removeCondition: {"result": "right"},
			notComplete:     {"result": "left"},
		}}).
		AddActor(assistantWhere, base.Const{Value: map[string]any{"role": spec.RoleAssistant}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{assistant: {"value": "where"}}}).
		AddActor(assistant, base.ValueMatchesWhere{}, &graph.NodeOptions{Next: []string{addCondition}, Keymaps: map[string]map[string]string{addCondition: {"result": "right"}}}).
		AddActor(toolWhere, base.Const{Value: map[string]any{"role": spec.RoleTool}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{tool: {"value": "where"}}}).
		AddActor(tool, base.ValueMatchesWhere{}, &graph.NodeOptions{Next: []string{removeRole}, Keymaps: map[string]map[string]string{removeRole: {"result": "left"}}}).
		AddActor(beforeSplit, base.Logic{Operator: "lt"}, &graph.NodeOptions{Next: []string{addCondition, removeRole, moveBoundary}, Keymaps: map[string]map[string]string{
			addCondition: {"result": "left"},
			removeRole:   {"result": "right"},
			moveBoundary: {"result": "left"},
		}}).
		AddActor(addCondition, base.Logic{Operator: "and"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectedCalls: {"result": "condition"}}}).
		AddActor(removeRole, base.Logic{Operator: "and"}, &graph.NodeOptions{Next: []string{removeCondition}, Keymaps: map[string]map[string]string{removeCondition: {"result": "left"}}}).
		AddActor(removeCondition, base.Logic{Operator: "and"}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectedResults: {"result": "condition"}}}).
		AddActor(notComplete, base.Logic{Operator: "not"}, &graph.NodeOptions{Next: []string{moveBoundary}, Keymaps: map[string]map[string]string{moveBoundary: {"result": "right"}}}).
		AddActor(moveBoundary, base.Logic{Operator: "and"}, &graph.NodeOptions{Next: []string{newBoundary}, Keymaps: map[string]map[string]string{newBoundary: {"result": "condition"}}}).
		AddActor(newBoundary, base.Select{}, &graph.NodeOptions{Next: []string{state}, Keymaps: map[string]map[string]string{state: {"result": "boundary"}}}).
		AddActor(callWhere, base.Const{Value: map[string]any{"type": spec.ToolCallMessage, "status": spec.StatusCompleted}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{callParts: {"value": "where"}}}).
		AddActor(callParts, base.ArrayFilterWhere{Where: map[string]any{"type": spec.ToolCallMessage, "status": spec.StatusCompleted}}, &graph.NodeOptions{Next: []string{selectedCalls}, Keymaps: map[string]map[string]string{selectedCalls: {"result": "whenTrue"}}}).
		AddActor(emptyArray, base.Const{Value: []any{}}, &graph.NodeOptions{Keymaps: map[string]map[string]string{selectedCalls: {"value": "whenFalse"}, selectedResults: {"value": "whenFalse"}}}).
		AddActor(selectedCalls, base.Select{}, &graph.NodeOptions{Next: []string{callReduce}, Keymaps: map[string]map[string]string{callReduce: {"result": "array"}}}).
		AddActor(callInitial, base.ObjectFrom{}, &graph.NodeOptions{Next: []string{callReduce}, Keymaps: map[string]map[string]string{callReduce: {"result": "initial"}}}).
		AddGraphActor("addReducer", buildContextSplitBoundaryAddReducerGraph, nil).
		AddActor(callReduce, base.ArrayReduce{Reducer: "addReducer"}, &graph.NodeOptions{Next: []string{resultReduce}, Keymaps: map[string]map[string]string{resultReduce: {"result": "initial"}}}).
		AddActor(selectedResults, base.Select{}, &graph.NodeOptions{Next: []string{resultReduce}, Keymaps: map[string]map[string]string{resultReduce: {"result": "array"}}}).
		AddGraphActor("deleteReducer", buildContextSplitBoundaryDeleteReducerGraph, nil).
		AddActor(resultReduce, base.ArrayReduce{Reducer: "deleteReducer"}, &graph.NodeOptions{Next: []string{resultPending}, Keymaps: map[string]map[string]string{resultPending: {"result": "value"}}}).
		AddActor(resultPending, base.ValueGetPath{Path: "pending"}, &graph.NodeOptions{Next: []string{state}, Keymaps: map[string]map[string]string{state: {"result": "pending"}}}).
		AddActor(state, base.ObjectFrom{}, &graph.NodeOptions{Next: []string{output}, Keymaps: map[string]map[string]string{output: {"result": "result"}}}).
		AddActor(output, base.Pass{}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"state", "item", "index"}}, &graph.NodeOptions{
			Next: []string{stateSplitPath, stateSplit, stateBoundaryPath, stateBoundary, statePendingPath, statePending, partsPath, parts, assistantWhere, assistant, toolWhere, tool, beforeSplit, callWhere, callParts, emptyArray},
			Keymaps: map[string]map[string]string{
				stateSplit:    {"state": "value"},
				stateBoundary: {"state": "value"},
				statePending:  {"state": "value"},
				callInitial:   {"index": "index"},
				parts:         {"item": "value"},
				assistant:     {"item": "value"},
				tool:          {"item": "value"},
				beforeSplit:   {"index": "left"},
				callParts:     {"item": "value"},
				newBoundary:   {"index": "whenTrue"},
			},
		}).
		SetEntry("_entry", nil).
		SetExit(output, nil).
		Build()
}

func buildContextSplitBoundaryAddReducerGraph() (*graph.Graph, error) {
	const (
		pendingPath = "pendingPath"
		pending     = "pending"
		indexPath   = "indexPath"
		index       = "index"
		idPath      = "idPath"
		id          = "id"
		setPending  = "setPending"
		setState    = "setState"
	)

	return (&graph.Builder{}).
		AddActor(pendingPath, base.Const{Value: "pending"}, &graph.NodeOptions{Next: []string{pending}, Keymaps: map[string]map[string]string{pending: {"value": "path"}}}).
		AddActor(pending, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{setPending: {"result": "object"}}}).
		AddActor(indexPath, base.Const{Value: "index"}, &graph.NodeOptions{Next: []string{index}, Keymaps: map[string]map[string]string{index: {"value": "path"}}}).
		AddActor(index, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{setPending: {"result": "value"}}}).
		AddActor(idPath, base.Const{Value: "toolCall.id"}, &graph.NodeOptions{Next: []string{id}, Keymaps: map[string]map[string]string{id: {"value": "path"}}}).
		AddActor(id, base.ValueGetPath{}, &graph.NodeOptions{Next: []string{setPending}, Keymaps: map[string]map[string]string{setPending: {"result": "key"}}}).
		AddActor(setPending, base.ObjectSetField{}, &graph.NodeOptions{Next: []string{setState}, Keymaps: map[string]map[string]string{setState: {"result": "value"}}}).
		AddActor(setState, base.ObjectSetField{Key: "pending"}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"state", "item"}}, &graph.NodeOptions{Next: []string{pendingPath, pending, indexPath, index, idPath, id}, Keymaps: map[string]map[string]string{
			pending:  {"state": "value"},
			index:    {"state": "value"},
			id:       {"item": "value"},
			setState: {"state": "object"},
		}}).
		SetEntry("_entry", nil).
		SetExit(setState, nil).
		Build()
}

func buildContextSplitBoundaryDeleteReducerGraph() (*graph.Graph, error) {
	const (
		pendingPath = "pendingPath"
		pending     = "pending"
		idPath      = "idPath"
		id          = "id"
		delete      = "delete"
		setState    = "setState"
	)

	return (&graph.Builder{}).
		AddActor(pendingPath, base.Const{Value: "pending"}, &graph.NodeOptions{Next: []string{pending}, Keymaps: map[string]map[string]string{pending: {"value": "path"}}}).
		AddActor(pending, base.ValueGetPath{}, &graph.NodeOptions{Keymaps: map[string]map[string]string{delete: {"result": "object"}}}).
		AddActor(idPath, base.Const{Value: "toolCall.id"}, &graph.NodeOptions{Next: []string{id}, Keymaps: map[string]map[string]string{id: {"value": "path"}}}).
		AddActor(id, base.ValueGetPath{}, &graph.NodeOptions{Next: []string{delete}, Keymaps: map[string]map[string]string{delete: {"result": "key"}}}).
		AddActor(delete, base.ObjectDeleteField{}, &graph.NodeOptions{Next: []string{setState}, Keymaps: map[string]map[string]string{setState: {"result": "value"}}}).
		AddActor(setState, base.ObjectSetField{Key: "pending"}, nil).
		AddActor("_entry", base.InputPick{Keys: []string{"state", "item"}}, &graph.NodeOptions{Next: []string{pendingPath, pending, idPath, id}, Keymaps: map[string]map[string]string{
			pending:  {"state": "value"},
			id:       {"item": "value"},
			setState: {"state": "object"},
		}}).
		SetEntry("_entry", nil).
		SetExit(setState, nil).
		Build()
}

func buildContextSplitBoundaryMinimumReducerGraph() (*graph.Graph, error) {
	const (
		less       = "less"
		selectNode = "select"
	)

	return (&graph.Builder{}).
		AddActor(less, base.Logic{Operator: "lt"}, &graph.NodeOptions{Next: []string{selectNode}, Keymaps: map[string]map[string]string{selectNode: {"result": "condition"}}}).
		AddActor(selectNode, base.Select{}, nil).
		AddActor("_entry", nil, &graph.NodeOptions{Next: []string{less}, Keymaps: map[string]map[string]string{
			less:       {"item": "left", "state": "right"},
			selectNode: {"item": "whenTrue", "state": "whenFalse"},
		}}).
		SetEntry("_entry", nil).
		SetExit(selectNode, nil).
		Build()
}
