package ai

import (
	"context"
	"fmt"

	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
)

// ToolCaller 执行一个 tool-call，调用对应的函数工具，并返回结果 parts。
// ToolCaller executes one tool-call, invokes the matching function tool, and returns result parts.
//
// toolCall 和 toolKey 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。toolCall 的 id 用于关联结果，name 用于选择工具，arguments 原样传给工具。
// toolCall and toolKey are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. toolCall's id associates the result, name selects the tool, and arguments are passed to the tool unchanged.
//
// Tool 不是 nil 时按名字从它取工具，不读 toolKey。返回的工具是 nil 时写成 not found。Tool 为 nil 时，用合并后的 toolKey 取资源，资源值是 spec.ToolGetter。函数是 nil 是节点错误。
// When Tool is not nil, it looks up the tool by name and toolKey is not read. A nil tool is reported as not found. When Tool is nil, the merged toolKey selects a resource whose value is spec.ToolGetter. A nil function is a node error.
//
// 没有 Tool、toolKey 为空、工具名不存在或调用结果为空时，结果 parts 仍返回给模型，不成为节点错误。toolKey 非空但资源取不到、资源值不是 spec.ToolGetter，或函数是 nil 时，是节点错误。
// No Tool, an empty toolKey, an unknown tool name, or an empty result is still returned to the model as result parts, not as a node error. A non-empty toolKey whose resource cannot be fetched, whose value is not spec.ToolGetter, or whose function is nil, is a node error.
type ToolCaller struct {
	Tool     spec.ToolGetter
	ToolKey  string        `json:"toolKey,omitempty"`
	ToolCall spec.ToolCall `json:"toolCall,omitempty"`
}

func (tc ToolCaller) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"toolKey":  objects.NewValue(tc.ToolKey),
		"toolCall": objects.NewValue(tc.ToolCall),
	})
	call, err := validation.RequireInputType[spec.ToolCall](input, "toolCall", "spec.ToolCall")
	if err != nil {
		return nil, fmt.Errorf("toolCaller err: %w", err)
	}
	lookup := tc.Tool
	if lookup == nil {
		toolKey, err := validation.RequireInputType[string](input, "toolKey", "string")
		if err != nil {
			return nil, fmt.Errorf("toolCaller err: %w", err)
		}
		if toolKey != "" {
			sp := graph.GetSpirit(ctx)
			if sp == nil {
				return nil, fmt.Errorf("toolCaller err: runtime not initialized")
			}
			resource, err := sp.GetResource(ctx, toolKey)
			if err != nil {
				return nil, fmt.Errorf("toolCaller err: %w", err)
			}
			parsed, ok := resource.(spec.ToolGetter)
			if !ok {
				return nil, fmt.Errorf("toolCaller err: resource %q is not spec.ToolGetter", toolKey)
			}
			if parsed == nil {
				return nil, fmt.Errorf("toolCaller err: resource %q returned nil", toolKey)
			}
			lookup = parsed
		}
	}
	var result []spec.Part
	var tool spec.Tool
	if lookup != nil {
		tool = lookup(call.Name)
	}
	if tool == nil {
		result = []spec.Part{{Type: spec.TextMessage, Content: "err : tool not found"}}
	} else {
		result = tool.Call(ctx, call.Arguments)
	}
	if len(result) == 0 {
		result = []spec.Part{{Type: spec.TextMessage}}
	}
	for i := range result {
		if result[i].Type == "" {
			result[i].Type = spec.TextMessage
		}
		result[i].ToolCall = call
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(result)}, nil
}

// LLMCaller 把 messages 发给模型，并返回生成的那一条消息。
// LLMCaller sends messages to a model and returns the one generated message.
//
// llmKey、toolDefsKey、eventName 和 messages 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。eventName 是模型增量事件的业务名，空字符串使用 spec.MessageStreamEvent。
// llmKey, toolDefsKey, eventName, and messages are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value. eventName is the business name of model part increments. An empty string uses spec.MessageStreamEvent.
//
// LLM 不是 nil 时每次调用都执行它，不读 llmKey。它返回 nil 是节点错误。LLM 为 nil 时，用合并后的 llmKey 取资源，资源值是 spec.LLMGetter，每次调用都执行它。函数是 nil 或返回 nil 是节点错误。
// When LLM is not nil, each call runs it and llmKey is not read. A nil model is a node error. When LLM is nil, the merged llmKey selects a resource whose value is spec.LLMGetter. Each call runs that function. A nil function or a nil model is a node error.
//
// model、stream、prompt、format、maxTokens、topP、temperature、thinking、tools、allowedTools 也可以写在节点上。指针或切片为 nil 表示没写，不覆盖已经拿到的模型。空字符串、false、0 和空切片是这次的值。键不存在或显式 nil 都是没传，用字段；字段也是 nil 时不覆盖模型。非 nil 的输入只替换这一次，不写回已经拿到的模型。这次的 prompt 接在模型原来的 prompt 后面。两边都不是空字符串时用空行隔开。空的 prompt 不另加内容。这次的工具列表是模型上的，再附上 toolDefsKey 取到的，再附上这次的 tools，同名保留后出现的。tools 没传不替换模型上的列表，空列表不附加。allowedTools 没传表示不过滤，空列表表示一个工具都不给。allowedTools 过滤合并后的列表。
// model, stream, prompt, format, maxTokens, topP, temperature, thinking, tools, and allowedTools can also be written on the node. A nil pointer or slice is unset and does not replace the model already obtained. An empty string, false, 0, or empty slice is a value for this call. A missing key and an explicit nil both count as omitted and use the field. A nil field does not replace the model. A present non-nil value replaces that field for this call only and is not written back. This call's prompt is appended after the model's prompt. When both are non-empty, a blank line separates them. An empty prompt adds nothing. The call's tools are the model's tools, then the definitions fetched by toolDefsKey, then tools. The same name keeps the later definition. An omitted tools value does not replace the model's list, and an empty list adds nothing. An omitted allowedTools list does not filter, while an empty list exposes no tools. allowedTools filters the combined list.
//
// 合并后的 toolDefsKey 为空时不取资源。非空时取资源，资源值是 spec.ToolDefsGetter，每次调用都执行它。函数是 nil 是节点错误。返回空列表时不附加。取到的定义附在模型工具后面、这次的 tools 前面。资源取不到，或资源值不是 spec.ToolDefsGetter，是节点错误。
// An empty merged toolDefsKey does not select a resource. A non-empty key selects a resource whose value is spec.ToolDefsGetter. Each call runs that function. A nil function is a node error. An empty list adds nothing. Definitions it returns are appended after the model's tools and before this call's tools. A resource that cannot be fetched, or a value that is not spec.ToolDefsGetter, is a node error.
//
// llmKey 找不到、资源不是 spec.LLMGetter、函数是 nil、函数返回 nil、messages 为空或模型错误，都是节点错误。没有模型不能当成文本结果继续。
// A missing llmKey, a resource that is not spec.LLMGetter, a nil function, a nil model, empty messages, or a model error is a node error. A call cannot continue as a text result without a model.
type LLMCaller struct {
	LLM          spec.LLMGetter
	LlmKey       string           `json:"llmKey,omitempty"`
	ToolDefsKey  string           `json:"toolDefsKey,omitempty"`
	EventName    string           `json:"eventName,omitempty"`
	Tools        []spec.ToolDef   `json:"tools,omitempty"`
	AllowedTools []string         `json:"allowedTools,omitempty"`
	Messages     []spec.Message   `json:"messages,omitempty"`
	Model        *string          `json:"model,omitempty"`
	Stream       *bool            `json:"stream,omitempty"`
	Prompt       *string          `json:"prompt,omitempty"`
	Format       jsonschema.Value `json:"format,omitempty"`
	MaxTokens    *int             `json:"maxTokens,omitempty"`
	TopP         *float64         `json:"topP,omitempty"`
	Temperature  *float64         `json:"temperature,omitempty"`
	Thinking     *string          `json:"thinking,omitempty"`
}

func (node LLMCaller) Perform(ctx context.Context, input map[string]*objects.Value) (output map[string]*objects.Value, err error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"llmKey":       objects.NewValue(node.LlmKey),
		"toolDefsKey":  objects.NewValue(node.ToolDefsKey),
		"eventName":    objects.NewValue(node.EventName),
		"messages":     objects.NewValue(node.Messages),
		"model":        objects.NewValue(node.Model),
		"stream":       objects.NewValue(node.Stream),
		"prompt":       objects.NewValue(node.Prompt),
		"format":       objects.NewValue(node.Format),
		"maxTokens":    objects.NewValue(node.MaxTokens),
		"topP":         objects.NewValue(node.TopP),
		"temperature":  objects.NewValue(node.Temperature),
		"thinking":     objects.NewValue(node.Thinking),
		"tools":        objects.NewValue(node.Tools),
		"allowedTools": objects.NewValue(node.AllowedTools),
	})
	messages, err := validation.RequireInputType[[]spec.Message](input, messagesKey, "[]spec.Message")
	if err != nil {
		return nil, fmt.Errorf("LLMCaller err: %w", err)
	}
	if len(messages) == 0 {
		return nil, fmt.Errorf("LLMCaller err: no input message")
	}
	lookup := node.LLM
	sp := graph.GetSpirit(ctx)
	var fromResource string
	if lookup == nil {
		if sp == nil {
			return nil, fmt.Errorf("LLMCaller err: runtime not initialized")
		}
		llmKey, err := validation.RequireInputType[string](input, "llmKey", "string")
		if err != nil {
			return nil, fmt.Errorf("LLMCaller err: %w", err)
		}
		resource, err := sp.GetResource(ctx, llmKey)
		if err != nil {
			return nil, fmt.Errorf("LLMCaller err: %w", err)
		}
		parsed, ok := resource.(spec.LLMGetter)
		if !ok {
			return nil, fmt.Errorf("LLMCaller err: resource %q is not spec.LLMGetter", llmKey)
		}
		lookup = parsed
		fromResource = llmKey
	}
	var llm spec.LLM
	if lookup != nil {
		llm = lookup()
	}
	if llm == nil {
		if node.LLM != nil {
			return nil, fmt.Errorf("LLMCaller err: nil model")
		}
		return nil, fmt.Errorf("LLMCaller err: resource %q returned nil", fromResource)
	}
	toolDefsKey, _, err := providedLLMValue[string](input, "toolDefsKey", "string")
	if err != nil {
		return nil, fmt.Errorf("LLMCaller err: %w", err)
	}
	var keyDefs []spec.ToolDef
	if toolDefsKey != nil && *toolDefsKey != "" {
		if sp == nil {
			return nil, fmt.Errorf("LLMCaller err: runtime not initialized")
		}
		resource, err := sp.GetResource(ctx, *toolDefsKey)
		if err != nil {
			return nil, fmt.Errorf("LLMCaller err: %w", err)
		}
		defsFunc, ok := resource.(spec.ToolDefsGetter)
		if !ok {
			return nil, fmt.Errorf("LLMCaller err: resource %q is not spec.ToolDefsGetter", *toolDefsKey)
		}
		if defsFunc == nil {
			return nil, fmt.Errorf("LLMCaller err: resource %q returned nil", *toolDefsKey)
		}
		keyDefs = defsFunc()
	}
	settings, err := readSettings(input, llm.Tools(), keyDefs)
	if err != nil {
		return nil, fmt.Errorf("LLMCaller err: %w", err)
	}
	llm = settings.apply(llm)
	emitter := spec.NewStreamEmitter(sp, objects.ValueTo[string](input["eventName"]))
	generated, _, _, err := llm.Call(ctx, messages, emitter)
	if err != nil {
		return nil, fmt.Errorf("LLMCaller err: %w", err)
	}
	return map[string]*objects.Value{messageKey: objects.NewValue(generated)}, nil
}

type llmSettings struct {
	model          string
	setModel       bool
	stream         bool
	setStream      bool
	prompt         string
	setPrompt      bool
	format         jsonschema.Value
	setFormat      bool
	topP           *float64
	setTopP        bool
	temperature    *float64
	setTemperature bool
	maxTokens      *int
	setMaxTokens   bool
	thinking       string
	setThinking    bool
	tools          []spec.ToolDef
	setTools       bool
}

func readSettings(input map[string]*objects.Value, baseTools []spec.ToolDef, keyDefs []spec.ToolDef) (llmSettings, error) {
	var settings llmSettings
	model, hasModel, err := providedLLMValue[string](input, "model", "string")
	if err != nil {
		return settings, err
	}
	if hasModel {
		settings.setModel = true
		if model != nil {
			settings.model = *model
		}
	}
	stream, hasStream, err := providedLLMValue[bool](input, "stream", "boolean")
	if err != nil {
		return settings, err
	}
	if hasStream {
		settings.setStream = true
		if stream != nil {
			settings.stream = *stream
		}
	}
	prompt, hasPrompt, err := providedLLMValue[string](input, "prompt", "string")
	if err != nil {
		return settings, err
	}
	if hasPrompt {
		settings.setPrompt = true
		if prompt != nil {
			settings.prompt = *prompt
		}
	}
	format, hasFormat, err := providedLLMValue[jsonschema.Value](input, "format", "object")
	if err != nil {
		return settings, err
	}
	if hasFormat {
		settings.setFormat = true
		if format != nil {
			settings.format = *format
		}
	}
	topP, hasTopP, err := providedLLMValue[float64](input, "topP", "number")
	if err != nil {
		return settings, err
	}
	if hasTopP {
		settings.setTopP = true
		settings.topP = topP
	}
	temperature, hasTemperature, err := providedLLMValue[float64](input, "temperature", "number")
	if err != nil {
		return settings, err
	}
	if hasTemperature {
		settings.setTemperature = true
		settings.temperature = temperature
	}
	maxTokens, hasMaxTokens, err := providedLLMValue[int](input, "maxTokens", "number")
	if err != nil {
		return settings, err
	}
	if hasMaxTokens {
		settings.setMaxTokens = true
		settings.maxTokens = maxTokens
	}
	thinking, hasThinking, err := providedLLMValue[string](input, "thinking", "string")
	if err != nil {
		return settings, err
	}
	if hasThinking {
		settings.setThinking = true
		if thinking != nil {
			settings.thinking = *thinking
		}
	}
	tools, hasTools, err := providedLLMValue[[]spec.ToolDef](input, "tools", "[]spec.ToolDef")
	if err != nil {
		return settings, err
	}
	allowedTools, hasAllowedTools, err := providedLLMValue[[]string](input, "allowedTools", "array<string>")
	if err != nil {
		return settings, err
	}
	if hasTools || hasAllowedTools || len(keyDefs) > 0 {
		merged := append([]spec.ToolDef(nil), baseTools...)
		merged = append(merged, keyDefs...)
		if tools != nil {
			merged = append(merged, (*tools)...)
		}
		merged = preferLaterToolDefs(merged)
		if hasAllowedTools {
			var names []string
			if allowedTools != nil {
				names = *allowedTools
			}
			merged = filterAllowedTools(merged, names)
		}
		settings.tools = merged
		settings.setTools = true
	}
	return settings, nil
}

func (settings llmSettings) apply(llm spec.LLM) spec.LLM {
	if settings.setModel {
		llm = llm.WithModel(settings.model)
	}
	if settings.setStream {
		llm = llm.WithStream(settings.stream)
	}
	if settings.setPrompt {
		prompt := llm.Prompt()
		if prompt != "" && settings.prompt != "" {
			prompt += "\n\n"
		}
		llm = llm.WithPrompt(prompt + settings.prompt)
	}
	if settings.setFormat {
		llm = llm.WithFormat(settings.format)
	}
	if settings.setTopP {
		llm = llm.WithTopP(settings.topP)
	}
	if settings.setTemperature {
		llm = llm.WithTemperature(settings.temperature)
	}
	if settings.setMaxTokens {
		llm = llm.WithMaxTokens(settings.maxTokens)
	}
	if settings.setThinking {
		llm = llm.WithThinking(settings.thinking)
	}
	if settings.setTools {
		llm = llm.WithTools(settings.tools)
	}
	return llm
}

// 键不存在或值为 nil 都是没传。返回的指针是 nil，第二个结果是 false。
// A missing key and a nil value both count as omitted. The pointer is nil and the second result is false.
func providedLLMValue[T any](input map[string]*objects.Value, key, typeName string) (*T, bool, error) {
	value, ok := input[key]
	if !ok || value == nil || value.IsNil() {
		return nil, false, nil
	}
	parsed, err := validation.RequireValueType[T](fmt.Sprintf("input %q", key), value, typeName)
	if err != nil {
		return nil, true, err
	}
	return &parsed, true, nil
}

// preferLaterToolDefs 同名工具保留后出现的定义。
// preferLaterToolDefs keeps the later definition when tool names repeat.
func preferLaterToolDefs(defs []spec.ToolDef) []spec.ToolDef {
	index := make(map[string]int, len(defs))
	result := make([]spec.ToolDef, 0, len(defs))
	for _, def := range defs {
		if at, exists := index[def.Name]; exists {
			result[at] = def
			continue
		}
		index[def.Name] = len(result)
		result = append(result, def)
	}
	return result
}

func filterAllowedTools(tools []spec.ToolDef, allowed []string) []spec.ToolDef {
	names := make(map[string]struct{}, len(allowed))
	for _, name := range allowed {
		names[name] = struct{}{}
	}
	filtered := make([]spec.ToolDef, 0, len(tools))
	for _, tool := range tools {
		if _, exists := names[tool.Name]; exists {
			filtered = append(filtered, tool)
		}
	}
	return filtered
}
