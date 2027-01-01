package spec

import (
	"context"
	"fmt"
	"mime"
	"net/url"
	"sort"
	"strings"

	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/objects"
)

const (
	RoleUser      string = "user"
	RoleAssistant string = "assistant"
	RoleSystem    string = "system"
	RoleDeveloper string = "developer"
	RoleTool      string = "tool"

	StatusInProgress int = -1
	StatusCompleted  int = 0
	StatusIncomplete int = 1

	ToolCallMessage string = "toolCall"
	TextMessage     string = "text"
	ImageMessage    string = "image"
	AudioMessage    string = "audio"
	VideoMessage    string = "video"
	FileMessage     string = "file"

	ClassDefault   string = ""
	ClassReasoning string = "reasoning"
	ClassRefusal   string = "refusal"
)

// LLM 实例可能被同一 Agent 图的多个 frame 或多个 Run 并发调用；有状态实现必须自行保证并发安全。
// An LLM may be called concurrently by several frames of one Agent graph or by several Runs. A stateful implementation must be concurrency-safe.
type LLM interface {
	// 流式输出时，EmitMessagePart 发出这一段的 id、role、index 和当前内容。最终结果是这一轮消息。
	// While streaming, EmitMessagePart sends the id, role, index, and current content of one part. The final result is that one turn.
	Call(ctx context.Context, inputMessages []Message, emitter StreamEmitter) (message Message, usage Usage, meta map[string]any, err error)
	// WithTools 返回使用这份工具定义的模型，不修改原来的值。
	// WithTools returns a model that uses these tool definitions, without changing the original value.
	WithTools(tools []ToolDef) LLM
	// WithPrompt 返回使用这段 prompt 的模型，不修改原来的值。
	// WithPrompt returns a model that uses this prompt, without changing the original value.
	WithPrompt(prompt string) LLM
	// WithModel 返回使用这个模型名的值，不修改原来的值。
	// WithModel returns a value that uses this model name, without changing the original value.
	WithModel(model string) LLM
	// WithStream 返回使用这个 stream 设置的值，不修改原来的值。
	// WithStream returns a value that uses this stream setting, without changing the original value.
	WithStream(stream bool) LLM
	// WithFormat 返回使用这份 format 的值，不修改原来的值。
	// WithFormat returns a value that uses this format, without changing the original value.
	WithFormat(format jsonschema.Value) LLM
	// WithMaxTokens 返回使用这个 maxTokens 的值，不修改原来的值。nil 表示不传。
	// WithMaxTokens returns a value that uses this maxTokens, without changing the original value. nil omits it.
	WithMaxTokens(maxTokens *int) LLM
	// WithTopP 返回使用这个 topP 的值，不修改原来的值。nil 表示不传。
	// WithTopP returns a value that uses this topP, without changing the original value. nil omits it.
	WithTopP(topP *float64) LLM
	// WithTemperature 返回使用这个 temperature 的值，不修改原来的值。nil 表示不传。
	// WithTemperature returns a value that uses this temperature, without changing the original value. nil omits it.
	WithTemperature(temperature *float64) LLM
	// WithThinking 返回使用这个思考强度的值，不修改原来的值。空字符串表示不传。
	// WithThinking returns a value that uses this thinking level, without changing the original value. An empty string omits it.
	WithThinking(thinking string) LLM
	// Tools 返回当前这份模型使用的工具定义，不修改原来的值。
	// Tools returns the tool definitions this model value uses, without changing the original value.
	Tools() []ToolDef
	// Prompt 返回当前这份模型使用的 prompt，不修改原来的值。
	// Prompt returns the prompt this model value uses, without changing the original value.
	Prompt() string
	// Model 返回当前这份模型使用的模型名，不修改原来的值。
	// Model returns the model name this model value uses, without changing the original value.
	Model() string
	// Stream 返回当前这份模型是否流式输出，不修改原来的值。
	// Stream returns whether this model value streams, without changing the original value.
	Stream() bool
	// Format 返回当前这份模型使用的 format，不修改原来的值。
	// Format returns the format this model value uses, without changing the original value.
	Format() jsonschema.Value
	// MaxTokens 返回当前这份模型使用的 maxTokens，不修改原来的值。nil 表示不传。
	// MaxTokens returns the maxTokens this model value uses, without changing the original value. nil means it is omitted.
	MaxTokens() *int
	// TopP 返回当前这份模型使用的 topP，不修改原来的值。nil 表示不传。
	// TopP returns the topP this model value uses, without changing the original value. nil means it is omitted.
	TopP() *float64
	// Temperature 返回当前这份模型使用的 temperature，不修改原来的值。nil 表示不传。
	// Temperature returns the temperature this model value uses, without changing the original value. nil means it is omitted.
	Temperature() *float64
	// Thinking 返回当前这份模型使用的思考强度，不修改原来的值。空字符串表示不传。
	// Thinking returns the thinking level this model value uses, without changing the original value. An empty string means it is omitted.
	Thinking() string
}

// Tool 实例可能被同一 Agent 图的多个 frame 或多个 Run 并发调用；有状态实现必须自行保证并发安全。
// A Tool may be called concurrently by several frames of one Agent graph or by several Runs. A stateful implementation must be concurrency-safe.
type Tool interface {
	// Def 返回展示给模型的工具定义。Name 必须和调用时的工具名一致。
	// Def returns the tool definition shown to the model. Name must match the name used to call the tool.
	Def() ToolDef
	// Call 执行一次工具调用。返回的 parts 按顺序各是一种内容，类型用消息段的类型。
	// Call runs one tool call. The returned parts are the contents in order, and each part uses a message part type.
	Call(ctx context.Context, input string) []Part
}

// ToolGetter 按名字返回一个工具。没有这个名字，或这次没有工具表，工具是 nil。它本身不是 Tool。
// ToolGetter returns one tool by name. The tool is nil when the name is absent, or when this call has no tool table. It is not itself a Tool.
type ToolGetter func(string) Tool

// ToolDefsGetter 按当前工具表返回定义。没有工具表或空表返回空切片。nil 工具不出现在结果里。它本身不是 Tool。
// ToolDefsGetter returns definitions from the current tool table. No table, or an empty table, returns an empty slice. A nil tool is absent from the result. It is not itself a Tool.
type ToolDefsGetter func() []ToolDef

// LLMGetter 返回这次调用使用的模型。返回 nil 表示这次没有模型。它本身不是 LLM。
// LLMGetter returns the model used for this call. A nil result means this call has no model. It is not itself an LLM.
type LLMGetter func() LLM

// ToolsGetter 返回当前工具表。返回 nil 表示这批工具不存在。空 map 表示没有工具。它本身不是 Tool。
// ToolsGetter returns the current tool table. A nil result means this tool table is absent. An empty map means there are no tools. It is not itself a Tool.
type ToolsGetter func() map[string]Tool

// ToolDefs 按名字顺序把函数工具转换成工具定义。nil 工具跳过。定义名为空或和键不一致时，用 map 的键。
// ToolDefs converts function tools into tool definitions, ordered by name. A nil tool is skipped. An empty definition name, or one that differs from the key, uses the map key.
func ToolDefs(tools map[string]Tool) []ToolDef {
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	defs := make([]ToolDef, 0, len(names))
	for _, name := range names {
		tool := tools[name]
		if tool == nil {
			continue
		}
		def := tool.Def()
		if def.Name != name {
			def.Name = name
		}
		defs = append(defs, def)
	}
	return defs
}

type StreamEmitter interface {
	EmitMessagePart(id, role string, index int, part Part)
	EmitEvent(name string, data map[string]*objects.Value)
}

// MessageStreamEvent 是没指定事件名时，StreamEmitter 发送一段增量使用的业务事件名。
// MessageStreamEvent is the business event name StreamEmitter uses for one part increment when no name is given.
const MessageStreamEvent = "message"

type streamEmitter struct {
	name      string
	emitEvent func(name string, data map[string]*objects.Value)
}

// NewStreamEmitter 将通用事件出口适配为 AI 流输出接口。name 是增量事件的业务名。空字符串使用 MessageStreamEvent。
// NewStreamEmitter adapts a generic event outlet to the AI stream output interface. name is the business name of part increments. An empty string uses MessageStreamEvent.
func NewStreamEmitter(emitter interface {
	EmitEvent(name string, data map[string]*objects.Value)
}, name string) StreamEmitter {
	if emitter == nil {
		return nil
	}
	if name == "" {
		name = MessageStreamEvent
	}
	return streamEmitter{name: name, emitEvent: emitter.EmitEvent}
}

func (e streamEmitter) EmitMessagePart(id, role string, index int, part Part) {
	e.emitEvent(e.name, map[string]*objects.Value{
		"id":    objects.NewValue(id),
		"role":  objects.NewValue(role),
		"index": objects.NewValue(index),
		"part":  objects.NewValue(part),
	})
}

func (e streamEmitter) EmitEvent(name string, data map[string]*objects.Value) {
	e.emitEvent(name, data)
}

// Message 是一轮发言。内容只在 Parts 里，每个 Part 一种类型。
// Message is one turn. Content lives only in Parts, and each Part has one type.
type Message struct {
	Id    string `json:"id,omitempty"`
	Role  string `json:"role,omitempty"`
	Parts []Part `json:"parts,omitempty"`
}

// IsCompleted reports whether every part in the message is completed.
func (m Message) IsCompleted() bool {
	for _, part := range m.Parts {
		if part.Status != StatusCompleted {
			return false
		}
	}
	return true
}

// ToolResultGroups groups the parts of a non-empty tool message by call id, preserving first-seen group order.
func (m Message) ToolResultGroups() ([][]Part, error) {
	if m.Role != RoleTool {
		return nil, fmt.Errorf("tool result message has role %q, want %q", m.Role, RoleTool)
	}
	if len(m.Parts) == 0 {
		return nil, fmt.Errorf("tool result has no parts")
	}
	groups := make([][]Part, 0, len(m.Parts))
	groupIndexes := make(map[string]int, len(m.Parts))
	for _, part := range m.Parts {
		if part.ToolCall.Id == "" {
			return nil, fmt.Errorf("tool result part has no tool call")
		}
		index, ok := groupIndexes[part.ToolCall.Id]
		if !ok {
			index = len(groups)
			groupIndexes[part.ToolCall.Id] = index
			groups = append(groups, nil)
		}
		groups[index] = append(groups[index], part)
	}
	return groups, nil
}

// Part 是一轮发言里的一段。Type 是这段的类型，Content 是这段的内容。
// Part is one piece of a turn. Type is the piece's type, and Content is its content.
//
// role 为 tool 的消息里，Part 用 ToolCall 指向它回答的调用。同一次调用的多个 part 带同一个 ToolCall，不同调用的 part 用各自的 id。type 为 toolCall 的 Part 本身就是一次调用。
// In a role=tool message, a Part's ToolCall identifies the call it answers. Parts of one call share that ToolCall, and parts of different calls keep their own ids. A Part of type toolCall is a call itself.
type Part struct {
	Type           string   `json:"type,omitempty"`
	Content        string   `json:"content,omitempty"`
	Class          string   `json:"class,omitempty"`
	Signature      string   `json:"signature,omitempty"`
	ToolCall       ToolCall `json:"toolCall,omitempty"`
	Status         int      `json:"status,omitempty"`
	Cache          bool     `json:"cache,omitempty"`
	CurContPatch   string   `json:"curContPatch,omitempty"`
	CurReasonPatch string   `json:"curReasonPatch,omitempty"`
}

func (p Part) IsText() bool {
	return p.Type == "" || p.Type == TextMessage
}

func (p *Part) IsBase64Content() (ok bool, typ, format, content string) {
	if strings.HasPrefix(p.Content, "data:") {
		parts := strings.SplitN(p.Content, ",", 2)
		if len(parts) == 2 && strings.HasSuffix(parts[0], ";base64") {
			meta := strings.TrimPrefix(strings.TrimSuffix(parts[0], ";base64"), "data:")
			mediaType, _, err := mime.ParseMediaType(meta)
			if err == nil {
				meta = mediaType
			}
			metaParts := strings.SplitN(meta, "/", 2)
			typ = metaParts[0]
			format = metaParts[len(metaParts)-1]
			content = parts[1]
			ok = true
			return
		}
	}
	return
}

func (p *Part) IsUrlContent() (ok bool) {
	u, err := url.ParseRequestURI(p.Content)
	if err == nil {
		ok = u.Scheme != "" && u.Host != ""
	}
	return
}

type ToolCall struct {
	Id          string `json:"id,omitempty"`
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
	CurArgPatch string `json:"curArgPatch,omitempty"`
}

type Usage struct {
	// InputTokens 不包含 cache creation 和 cache read。
	// InputTokens excludes cache creation and cache read.
	InputTokens              int `json:"input_tokens,omitempty"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens,omitempty"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens,omitempty"`
	OutputTokens             int `json:"output_tokens,omitempty"`
}

type ToolDef struct {
	// Type        string         `json:"type"`
	Name        string           `json:"name"`
	Description string           `json:"description"`
	InputSchema jsonschema.Value `json:"inputSchema"`
	// Response    string         `json:"response"`
	Cache bool `json:"cache"`
}
