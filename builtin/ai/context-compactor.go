package ai

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/objects"
)

const defaultCompactorPrompt = "Summarize the earlier conversation as an observer, and keep the important facts, decisions, and unfinished items needed for later reasoning."

// ContextCompactor 在 messages 的 token 估算达到 threshold 时，总结较早的对话，末尾至少保留 latest 个 token。
// ContextCompactor summarizes older messages once the estimated token count reaches threshold, and keeps at least the last latest tokens.
//
// messages、llmKey、threshold、latest 和 prompt 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// messages, llmKey, threshold, latest, and prompt are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// threshold 为 0 时用 100000，latest 为 0 时用 20000；若 20000 不小于 threshold，则改为 threshold 减 1。显式写出的 latest 必须小于 threshold。prompt 为空时用默认总结要求。按 token 估算，不是消息条数。开头连续的 system 和 developer 消息留在原位，不送去总结。latest 是末尾至少保留的 token。切点只为了不拆开跨在上面的工具调用才往左让。LLM 不是 nil 时每次调用都执行它，不读 llmKey。它返回 nil 是节点错误。LLM 为 nil 时，用合并后的 llmKey 取资源，资源值是 spec.LLMGetter，每次调用都执行它。函数是 nil 或返回 nil 是节点错误。没有可用的总结时返回原来的 messages。
// A threshold of 0 uses 100000, and a latest of 0 uses 20000; if 20000 is not less than threshold, it becomes threshold minus 1. An explicit latest must be less than threshold. An empty prompt uses the default summary instruction. The count is an estimate of tokens, not the number of messages. Leading system and developer messages stay in place and are not summarized. latest is the minimum number of trailing tokens to keep. The cut moves left only to keep a tool call that crosses it together. When LLM is not nil, each call runs it and llmKey is not read. A nil model is a node error. When LLM is nil, the merged llmKey selects a resource whose value is spec.LLMGetter. Each call runs that function. A nil function or a nil model is a node error. When no usable summary is produced, the original messages are returned.
//
// 输出 messages 是压缩后的或原来的消息。compacted 表示这次是否写入了总结。reason 在没有压缩时说明原因，压缩成功时为空字符串。
// The messages output is the compacted or original list. compacted reports whether a summary was written. reason explains a skip, and is empty after a summary is written.
type ContextCompactor struct {
	LLM       spec.LLMGetter
	LlmKey    string         `json:"llmKey,omitempty"`
	Messages  []spec.Message `json:"messages,omitempty"`
	Threshold uint           `json:"threshold,omitempty"`
	Latest    uint           `json:"latest,omitempty"`
	Prompt    string         `json:"prompt,omitempty"`
}

func (node ContextCompactor) Perform(ctx context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"llmKey":    objects.NewValue(node.LlmKey),
		"messages":  objects.NewValue(node.Messages),
		"threshold": objects.NewValue(node.Threshold),
		"latest":    objects.NewValue(node.Latest),
		"prompt":    objects.NewValue(node.Prompt),
	})
	messages, err := validation.RequireInputType[[]spec.Message](input, messagesKey, "[]spec.Message")
	if err != nil {
		return nil, fmt.Errorf("ContextCompactor err: %w", err)
	}
	threshold, err := validation.InputOrZero[uint](input, "threshold")
	if err != nil {
		return nil, fmt.Errorf("ContextCompactor err: %w", err)
	}
	latest, err := validation.InputOrZero[uint](input, "latest")
	if err != nil {
		return nil, fmt.Errorf("ContextCompactor err: %w", err)
	}
	prompt, err := validation.InputOrZero[string](input, "prompt")
	if err != nil {
		return nil, fmt.Errorf("ContextCompactor err: %w", err)
	}
	if threshold == 0 {
		threshold = 100000
	}
	if latest == 0 {
		latest = 20000
		if latest >= threshold {
			latest = threshold - 1
		}
	} else if latest >= threshold {
		return nil, fmt.Errorf("ContextCompactor err: latest must be less than threshold")
	}
	if prompt == "" {
		prompt = defaultCompactorPrompt
	}
	modelLookup := node.LLM
	var fromResource string
	if modelLookup == nil {
		spirit := graph.GetSpirit(ctx)
		if spirit == nil {
			return nil, fmt.Errorf("ContextCompactor err: runtime not initialized")
		}
		llmKey, err := validation.RequireInputType[string](input, "llmKey", "string")
		if err != nil {
			return nil, fmt.Errorf("ContextCompactor err: %w", err)
		}
		resource, err := spirit.GetResource(ctx, llmKey)
		if err != nil {
			return nil, fmt.Errorf("ContextCompactor err: %w", err)
		}
		parsed, ok := resource.(spec.LLMGetter)
		if !ok {
			return nil, fmt.Errorf("ContextCompactor err: resource %q is not spec.LLMGetter", llmKey)
		}
		modelLookup = parsed
		fromResource = llmKey
	}
	var model spec.LLM
	if modelLookup != nil {
		model = modelLookup()
	}
	if model == nil {
		if node.LLM != nil {
			return nil, fmt.Errorf("ContextCompactor err: nil model")
		}
		return nil, fmt.Errorf("ContextCompactor err: resource %q returned nil", fromResource)
	}
	if messageTokenTotal(messages) < int(threshold) {
		return compactionSkipped(messages, "below threshold"), nil
	}
	prefix := 0
	for prefix < len(messages) && instructionRole(messages[prefix].Role) {
		prefix++
	}
	dialogue := messages[prefix:]
	older, recent := compactMessages(dialogue, int(latest))
	if len(older) == 0 {
		return compactionSkipped(messages, "no older messages to compact"), nil
	}
	promptMessage := spec.Message{
		Id:   uuid.NewString(),
		Role: spec.RoleUser,
		Parts: []spec.Part{{
			Type:    spec.TextMessage,
			Status:  spec.StatusCompleted,
			Content: prompt,
		}},
	}
	modelInput := make([]spec.Message, 0, prefix+len(older)+1)
	modelInput = append(modelInput, messages[:prefix]...)
	modelInput = append(modelInput, older...)
	modelInput = append(modelInput, promptMessage)
	reply, _, _, err := model.Call(ctx, modelInput, nil)
	if err != nil {
		return nil, fmt.Errorf("ContextCompactor err: %w", err)
	}
	text, ok := completedSummary(reply)
	if !ok {
		return compactionSkipped(messages, "compactor produced no completed summary"), nil
	}
	summary := spec.Message{
		Id:   uuid.NewString(),
		Role: spec.RoleSystem,
		Parts: []spec.Part{{
			Type:    spec.TextMessage,
			Status:  spec.StatusCompleted,
			Class:   spec.ClassDefault,
			Content: "Conversation summary:\n" + text,
		}},
	}
	compacted := make([]spec.Message, 0, prefix+1+len(recent))
	compacted = append(compacted, messages[:prefix]...)
	compacted = append(compacted, summary)
	compacted = append(compacted, recent...)
	return map[string]*objects.Value{
		messagesKey: objects.NewValue(compacted),
		"compacted": objects.NewValue(true),
		"reason":    objects.NewValue(""),
	}, nil
}

func compactionSkipped(messages []spec.Message, reason string) map[string]*objects.Value {
	return map[string]*objects.Value{
		messagesKey: objects.NewValue(messages),
		"compacted": objects.NewValue(false),
		"reason":    objects.NewValue(reason),
	}
}

func instructionRole(role string) bool {
	return role == spec.RoleSystem || role == spec.RoleDeveloper
}

func compactMessages(dialogue []spec.Message, latest int) ([]spec.Message, []spec.Message) {
	kept := 0
	cut := len(dialogue)
	for cut > 0 && kept < latest {
		kept += messageTokens(dialogue[cut-1])
		cut--
	}
	for _, group := range toolCallGroups(dialogue) {
		if group.start < cut && cut < group.end {
			cut = group.start
		}
	}
	return dialogue[:cut], dialogue[cut:]
}

type toolCallGroup struct {
	start int
	end   int
}

func toolCallGroups(dialogue []spec.Message) []toolCallGroup {
	groups := []toolCallGroup{}
	for index := 0; index < len(dialogue); {
		ids := toolCallIDs(dialogue[index])
		if len(ids) == 0 {
			index++
			continue
		}
		pending := map[string]struct{}{}
		for _, id := range ids {
			pending[id] = struct{}{}
		}
		end := index + 1
		for end < len(dialogue) && len(pending) > 0 && dialogue[end].Role == spec.RoleTool {
			for _, id := range toolResultIDs(dialogue[end]) {
				delete(pending, id)
			}
			end++
		}
		groups = append(groups, toolCallGroup{start: index, end: end})
		index = end
	}
	return groups
}

func toolCallIDs(message spec.Message) []string {
	if message.Role != spec.RoleAssistant {
		return nil
	}
	ids := []string{}
	for _, part := range message.Parts {
		if part.Type == spec.ToolCallMessage && part.ToolCall.Id != "" {
			ids = append(ids, part.ToolCall.Id)
		}
	}
	return ids
}

func toolResultIDs(message spec.Message) []string {
	ids := []string{}
	for _, part := range message.Parts {
		if part.ToolCall.Id != "" {
			ids = append(ids, part.ToolCall.Id)
		}
	}
	return ids
}

func messageTokenTotal(messages []spec.Message) int {
	total := 0
	for _, message := range messages {
		total += messageTokens(message)
	}
	return total
}

// messageTokens 估算一条消息占用的 token。ASCII 每 4 个字节算 1，其他字符每个算 1，再加固定的消息开销。这不是供应商的分词器。
// messageTokens estimates the tokens used by one message. Four ASCII bytes count as one token, every other rune counts as one, plus a fixed message overhead. This is not a provider tokenizer.
func messageTokens(message spec.Message) int {
	count := 4 + estimatedTokens(message.Role)
	for _, part := range message.Parts {
		count += estimatedTokens(part.Content)
		count += estimatedTokens(part.ToolCall.Id)
		count += estimatedTokens(part.ToolCall.Name)
		count += estimatedTokens(part.ToolCall.Arguments)
	}
	return count
}

func estimatedTokens(text string) int {
	ascii := 0
	other := 0
	for _, char := range text {
		if char < 128 {
			ascii++
			continue
		}
		other++
	}
	return (ascii+3)/4 + other
}

func partsCompleted(parts []spec.Part) bool {
	for _, part := range parts {
		if part.Status != spec.StatusCompleted {
			return false
		}
	}
	return true
}

func completedSummary(message spec.Message) (string, bool) {
	if message.Role != spec.RoleAssistant || !partsCompleted(message.Parts) {
		return "", false
	}
	text := ""
	for _, part := range message.Parts {
		if part.Status != spec.StatusCompleted || part.Class != spec.ClassDefault {
			continue
		}
		if part.Type != spec.TextMessage && part.Type != "" {
			continue
		}
		text += part.Content
	}
	if text == "" {
		return "", false
	}
	return text, true
}
