package llms

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/utils"
)

type Anthropic struct {
	Addr        string
	ApiKey      string
	Version     string
	CacheTTL    string
	AutoBase64  bool
	ExtraHeader map[string]string
	system      string
	stream      bool
	model       string
	tools       []spec.ToolDef
	BetaFlags   []string
	format      jsonschema.Value
	topP        *float64
	temperature *float64
	maxTokens   *int
	thinking    string
}

func (llm Anthropic) Tools() []spec.ToolDef { return slices.Clone(llm.tools) }

func (llm Anthropic) WithTools(tools []spec.ToolDef) spec.LLM {
	llm.tools = slices.Clone(tools)
	return llm
}

func (llm Anthropic) WithPrompt(prompt string) spec.LLM {
	llm.system = prompt
	return llm
}

func (llm Anthropic) WithModel(model string) spec.LLM {
	llm.model = model
	return llm
}

func (llm Anthropic) WithStream(stream bool) spec.LLM {
	llm.stream = stream
	return llm
}

func (llm Anthropic) WithFormat(format jsonschema.Value) spec.LLM {
	llm.format = format
	return llm
}

func (llm Anthropic) WithMaxTokens(maxTokens *int) spec.LLM {
	llm.maxTokens = maxTokens
	return llm
}

func (llm Anthropic) WithTopP(topP *float64) spec.LLM {
	llm.topP = topP
	return llm
}

func (llm Anthropic) WithTemperature(temperature *float64) spec.LLM {
	llm.temperature = temperature
	return llm
}

func (llm Anthropic) WithThinking(thinking string) spec.LLM {
	llm.thinking = thinking
	return llm
}

func (llm Anthropic) Prompt() string { return llm.system }

func (llm Anthropic) Model() string { return llm.model }

func (llm Anthropic) Stream() bool { return llm.stream }

func (llm Anthropic) Format() jsonschema.Value {
	if llm.format == nil {
		return nil
	}
	return maps.Clone(llm.format)
}

func (llm Anthropic) MaxTokens() *int {
	if llm.maxTokens == nil {
		return nil
	}
	value := *llm.maxTokens
	return &value
}

func (llm Anthropic) TopP() *float64 {
	if llm.topP == nil {
		return nil
	}
	value := *llm.topP
	return &value
}

func (llm Anthropic) Temperature() *float64 {
	if llm.temperature == nil {
		return nil
	}
	value := *llm.temperature
	return &value
}

func (llm Anthropic) Thinking() string { return llm.thinking }

func (llm Anthropic) Call(ctx context.Context, inputMessages []spec.Message, emitter spec.StreamEmitter) (message spec.Message, usage spec.Usage, meta map[string]any, err error) {
	if err = utils.Require(llm.Addr != "", "empty address"); err != nil {
		return
	}
	if err = utils.Require(len(inputMessages) > 0, "empty message"); err != nil {
		return
	}
	body, err := llm.buildBody(inputMessages)
	if err != nil {
		return
	}
	b, err := json.Marshal(body)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(ctx, "POST", llm.Addr, bytes.NewBuffer(b))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if llm.ApiKey != "" {
		req.Header.Set("x-api-key", llm.ApiKey)
	}
	if llm.Version != "" {
		req.Header.Set("anthropic-version", llm.Version)
	}
	if len(llm.BetaFlags) > 0 {
		req.Header.Set("anthropic-beta", strings.Join(llm.BetaFlags, ","))
	}
	if llm.ExtraHeader != nil {
		for k, v := range llm.ExtraHeader {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, readErr := io.ReadAll(resp.Body)
		if readErr != nil {
			err = readErr
			return
		}
		err = fmt.Errorf("anthropic request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		return
	}
	var res map[string]any
	streamEnded := false
	stopReason := ""
	if strings.Contains(resp.Header.Get("content-type"), "text/event-stream") {
		var line string
		reader := bufio.NewReader(resp.Body)
		for {
			line, err = reader.ReadString('\n')
			line = strings.Trim(line, " \r\n")
			if after, ok := strings.CutPrefix(line, "data:"); ok {
				data := after
				data = strings.Trim(data, " \r\n")
				chunk := map[string]any{}
				if err = json.Unmarshal([]byte(data), &chunk); err != nil {
					continue
				}
				chunkType, _ := chunk["type"].(string)
				switch chunkType {
				case "error":
					err = fmt.Errorf("anthropic stream error: %s", data)
				case "message_start":
					res, _ = chunk["message"].(map[string]any)
					_, usage, meta = llm.parseRes(res)
				case "content_block_start":
					id, _ := meta["id"].(string)
					role, _ := meta["role"].(string)
					index, _ := chunk["index"].(float64)
					block, _ := chunk["content_block"].(map[string]any)
					if message.Role == "" {
						message.Id = id
						message.Role = role
					}
					part := llm.partFromBlock(block)
					if part.Type == spec.ToolCallMessage {
						part.ToolCall.Arguments = ""
					}
					part.Status = spec.StatusIncomplete
					idx := int(index)
					for len(message.Parts) <= idx {
						message.Parts = append(message.Parts, spec.Part{})
					}
					message.Parts[idx] = part
					if emitter != nil {
						emitter.EmitMessagePart(message.Id, message.Role, idx, part)
					}
				case "content_block_delta":
					index, _ := chunk["index"].(float64)
					delta, _ := chunk["delta"].(map[string]any)
					idx := int(index)
					if idx < 0 || idx >= len(message.Parts) {
						break
					}
					part := &message.Parts[idx]
					switch part.Type {
					case spec.TextMessage:
						deltaCont, _ := delta["text"].(string)
						if delta["type"] == "thinking_delta" {
							part.Class = spec.ClassReasoning
							deltaCont, _ = delta["thinking"].(string)
						}
						if delta["type"] == "signature_delta" {
							signature, _ := delta["signature"].(string)
							part.Signature += signature
						}
						part.Content += deltaCont
						if part.Class == spec.ClassReasoning {
							part.CurReasonPatch = deltaCont
						} else {
							part.CurContPatch = deltaCont
						}
					case spec.ToolCallMessage:
						partialJson, _ := delta["partial_json"].(string)
						part.ToolCall.Arguments += partialJson
						part.ToolCall.CurArgPatch = partialJson
					}
					if emitter != nil {
						emitter.EmitMessagePart(message.Id, message.Role, idx, *part)
					}
				case "content_block_stop":
					index, _ := chunk["index"].(float64)
					idx := int(index)
					if idx < 0 || idx >= len(message.Parts) {
						break
					}
					part := &message.Parts[idx]
					part.Status = spec.StatusCompleted
					part.CurContPatch = ""
					part.CurReasonPatch = ""
					part.ToolCall.CurArgPatch = ""
					// start 里的 input 只是占位 {}。没有 delta 时，完成的工具调用就是这个空对象。
					// The input on start is only the {} placeholder. A finished tool call with no delta is that empty object.
					if part.Type == spec.ToolCallMessage && part.ToolCall.Arguments == "" {
						part.ToolCall.Arguments = "{}"
					}
					if emitter != nil {
						emitter.EmitMessagePart(message.Id, message.Role, idx, *part)
					}
				case "message_delta":
					delta, _ := chunk["delta"].(map[string]any)
					stopReason, _ = delta["stop_reason"].(string)
					if usageMap, ok := chunk["usage"].(map[string]any); ok {
						outputTokens, _ := usageMap["output_tokens"].(float64)
						usage.OutputTokens = int(outputTokens)
					}
					if delta["stop_reason"] == "refusal" {
						for i := range message.Parts {
							if message.Parts[i].IsText() && message.Parts[i].Class != spec.ClassReasoning {
								message.Parts[i].Class = spec.ClassRefusal
								if emitter != nil {
									emitter.EmitMessagePart(message.Id, message.Role, i, message.Parts[i])
								}
							}
						}
					}
					maps.Copy(meta, delta)
				case "message_stop":
					streamEnded = true
					for k, v := range chunk {
						if k == "type" {
							continue
						}
						meta[k] = v
					}
					for i := range message.Parts {
						part := &message.Parts[i]
						if part.Status == spec.StatusIncomplete || part.Status == spec.StatusCompleted || part.Status == spec.StatusInProgress {
							part.Status = spec.StatusCompleted
							if stopReason == "max_tokens" {
								part.Status = spec.StatusIncomplete
							}
							part.CurContPatch = ""
							part.CurReasonPatch = ""
							part.ToolCall.CurArgPatch = ""
							if emitter != nil {
								emitter.EmitMessagePart(message.Id, message.Role, i, *part)
							}
						}
					}
				}
			} else if line != "" {
				chunk := map[string]any{}
				if err = json.Unmarshal([]byte(line), &chunk); err != nil {
					continue
				}
				chunkType, _ := chunk["type"].(string)
				if err = utils.Require(chunkType != "error", line); err != nil {
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				break
			}
		}
		if err == nil && !streamEnded {
			err = fmt.Errorf("anthropic stream ended before message_stop")
		}
	} else {
		b, err = io.ReadAll(resp.Body)
		if err != nil {
			return
		}
		err = json.Unmarshal(b, &res)
		if err != nil {
			return
		}
		message, usage, meta = llm.parseRes(res)
	}
	return
}

func (llm Anthropic) buildBody(messages []spec.Message) (body map[string]any, err error) {
	msgs, err := llm.messagesToInput(messages)
	if err != nil {
		return
	}
	body = map[string]any{
		"messages": msgs,
	}
	if llm.stream {
		body["stream"] = true
	}
	if llm.model != "" {
		body["model"] = llm.model
	}
	if llm.system != "" {
		cc := map[string]any{
			"type": "ephemeral",
		}
		if llm.CacheTTL != "" {
			cc["ttl"] = llm.CacheTTL
		}
		body["system"] = []map[string]any{{
			"type":          "text",
			"text":          llm.system,
			"cache_control": cc,
		}}
	}
	if len(llm.tools) > 0 {
		var tools []map[string]any
		for _, t := range llm.tools {
			def := t
			e := map[string]any{
				"name":         def.Name,
				"description":  def.Description,
				"input_schema": def.InputSchema,
			}
			if def.Cache {
				cc := map[string]any{
					"type": "ephemeral",
				}
				if llm.CacheTTL != "" {
					cc["ttl"] = llm.CacheTTL
				}
				e["cache_control"] = cc
			}
			tools = append(tools, e)
		}
		body["tools"] = tools
	}
	if llm.maxTokens == nil {
		body["max_tokens"] = 8000
	} else {
		body["max_tokens"] = *llm.maxTokens
	}
	if llm.topP != nil {
		body["top_p"] = *llm.topP
	}
	if llm.temperature != nil {
		body["temperature"] = *llm.temperature
	}
	outputConfig := map[string]any{}
	if llm.format != nil {
		outputConfig["format"] = llm.format
	}
	if llm.thinking != "" {
		outputConfig["effort"] = llm.thinking
	}
	if len(outputConfig) != 0 {
		body["output_config"] = outputConfig
	}
	return
}

func (llm Anthropic) messagesToInput(messages []spec.Message) (msgs []map[string]any, err error) {
	for _, m := range messages {
		if m.Role == spec.RoleSystem || m.Role == spec.RoleDeveloper {
			// developer 没有对应角色，转成 system。顶层 system 只来自配置，不从 messages 合并。
			blocks := make([]map[string]any, 0, len(m.Parts))
			for _, part := range m.Parts {
				if err = utils.Requiref(part.IsText(), "unsupported %s message type: %s", m.Role, part.Type); err != nil {
					return
				}
				cont := map[string]any{
					"type": "text",
					"text": part.Content,
				}
				if part.Cache {
					cont["cache_control"] = llm.cacheControl()
				}
				blocks = append(blocks, cont)
			}
			if len(blocks) == 0 {
				continue
			}
			msgs = append(msgs, map[string]any{
				"role":    spec.RoleSystem,
				"content": blocks,
			})
			continue
		}
		if m.Role == spec.RoleTool {
			var turn []map[string]any
			turn, err = llm.toolResultMessage(m)
			if err != nil {
				return
			}
			msgs = append(msgs, turn...)
			continue
		}
		blocks := make([]map[string]any, 0, len(m.Parts))
		for _, part := range m.Parts {
			var block map[string]any
			if part.Type == spec.ToolCallMessage {
				var input map[string]any
				if err = json.Unmarshal([]byte(part.ToolCall.Arguments), &input); err != nil {
					return
				}
				if err = utils.Require(input != nil, "tool arguments must be a JSON object"); err != nil {
					return
				}
				block = map[string]any{
					"type":  "tool_use",
					"id":    part.ToolCall.Id,
					"name":  part.ToolCall.Name,
					"input": input,
				}
			} else {
				block, err = llm.contentBlock(part)
				if err != nil {
					return
				}
			}
			if part.Cache {
				block["cache_control"] = llm.cacheControl()
			}
			blocks = append(blocks, block)
		}
		msgs = append(msgs, map[string]any{
			"role":    m.Role,
			"content": blocks,
		})
	}
	return
}

func (llm Anthropic) cacheControl() map[string]any {
	cc := map[string]any{"type": "ephemeral"}
	if llm.CacheTTL != "" {
		cc["ttl"] = llm.CacheTTL
	}
	return cc
}

func (llm Anthropic) contentBlock(part spec.Part) (map[string]any, error) {
	if part.Type != "" && part.Type != spec.TextMessage && part.Type != spec.ImageMessage && part.Type != spec.FileMessage && part.Type != spec.ToolCallMessage {
		block := map[string]any{}
		if json.Unmarshal([]byte(part.Content), &block) == nil && block["type"] == part.Type {
			return block, nil
		}
	}
	if part.IsText() {
		part.Type = spec.TextMessage
	}
	supported := part.Type == spec.TextMessage || part.Type == spec.ImageMessage || part.Type == spec.FileMessage
	if err := utils.Requiref(supported, "unsupported message type: %s", part.Type); err != nil {
		return nil, err
	}
	cont := map[string]any{}
	switch part.Type {
	case spec.TextMessage:
		if part.Class == spec.ClassReasoning {
			if err := utils.Require(part.Signature != "", "reasoning block has no signature"); err != nil {
				return nil, err
			}
			cont["type"] = "thinking"
			cont["thinking"] = part.Content
			cont["signature"] = part.Signature
		} else {
			cont["type"] = "text"
		}
		if part.Class != spec.ClassReasoning {
			cont["text"] = part.Content
		}
	case spec.ImageMessage:
		cont["type"] = "image"
		ok, typ, format, content := part.IsBase64Content()
		if !ok && part.IsUrlContent() {
			if llm.AutoBase64 {
				var err error
				typ, format, content, err = urlToBase64(part.Content)
				if err != nil {
					return nil, err
				}
				ok = true
			} else {
				cont["source"] = map[string]any{
					"type": "url",
					"url":  part.Content,
				}
				ok = true
			}
		}
		if err := utils.Require(ok, "unsupported image content format"); err != nil {
			return nil, err
		}
		if _, exist := cont["source"]; !exist {
			cont["source"] = map[string]any{
				"type":       "base64",
				"media_type": fmt.Sprintf("%s/%s", typ, format),
				"data":       content,
			}
		}
	case spec.FileMessage:
		cont["type"] = "document"
		ok, typ, format, content := part.IsBase64Content()
		if !ok && part.IsUrlContent() {
			if llm.AutoBase64 {
				var err error
				typ, format, content, err = urlToBase64(part.Content)
				if err != nil {
					return nil, err
				}
				ok = true
			} else {
				cont["source"] = map[string]any{
					"type": "url",
					"url":  part.Content,
				}
				ok = true
			}
		}
		if err := utils.Require(ok, "unsupported file content format"); err != nil {
			return nil, err
		}
		if _, exist := cont["source"]; !exist {
			cont["source"] = map[string]any{
				"type":       "base64",
				"media_type": fmt.Sprintf("%s/%s", typ, format),
				"data":       content,
			}
		}
	}
	return cont, nil
}

func (llm Anthropic) toolResultMessage(m spec.Message) ([]map[string]any, error) {
	groups, err := m.ToolResultGroups()
	if err != nil {
		return nil, err
	}
	blocks := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		result := map[string]any{
			"type":        "tool_result",
			"tool_use_id": group[0].ToolCall.Id,
		}
		textOnly := len(group) == 1 && group[0].IsText()
		if textOnly {
			result["content"] = group[0].Content
		} else {
			content := make([]map[string]any, 0, len(group))
			for _, part := range group {
				block, blockErr := llm.contentBlock(part)
				if blockErr != nil {
					return nil, blockErr
				}
				content = append(content, block)
			}
			result["content"] = content
		}
		for _, part := range group {
			if part.Cache {
				result["cache_control"] = llm.cacheControl()
				break
			}
		}
		blocks = append(blocks, result)
	}
	return []map[string]any{{
		"role":    spec.RoleUser,
		"content": blocks,
	}}, nil
}

func (llm Anthropic) parseRes(res map[string]any) (message spec.Message, usage spec.Usage, meta map[string]any) {
	meta = maps.Clone(res)
	_usage, _ := meta["usage"].(map[string]any)
	ti, _ := _usage["input_tokens"].(float64)
	to, _ := _usage["output_tokens"].(float64)
	tc, _ := _usage["cache_creation_input_tokens"].(float64)
	tr, _ := _usage["cache_read_input_tokens"].(float64)
	usage.InputTokens = int(ti)
	usage.OutputTokens = int(to)
	usage.CacheCreationInputTokens = int(tc)
	usage.CacheReadInputTokens = int(tr)
	id, _ := res["id"].(string)
	role, _ := res["role"].(string)
	if role == "" {
		role = spec.RoleAssistant
	}
	message = spec.Message{Id: id, Role: role}
	output, _ := res["content"].([]any)
	stopReason, _ := res["stop_reason"].(string)
	for _, i := range output {
		item, _ := i.(map[string]any)
		part := llm.partFromBlock(item)
		if stopReason == "refusal" && part.IsText() && part.Class != spec.ClassReasoning {
			part.Class = spec.ClassRefusal
		}
		message.Parts = append(message.Parts, part)
	}
	return
}

func (llm Anthropic) partFromBlock(item map[string]any) spec.Part {
	itemType, _ := item["type"].(string)
	switch itemType {
	case "text":
		text, _ := item["text"].(string)
		return spec.Part{Type: spec.TextMessage, Content: text}
	case "thinking":
		text, _ := item["thinking"].(string)
		signature, _ := item["signature"].(string)
		return spec.Part{Type: spec.TextMessage, Class: spec.ClassReasoning, Signature: signature, Content: text}
	case "tool_use":
		b, _ := json.Marshal(item["input"])
		args := string(b)
		id, _ := item["id"].(string)
		name, _ := item["name"].(string)
		return spec.Part{
			Type: spec.ToolCallMessage,
			ToolCall: spec.ToolCall{
				Id:        id,
				Name:      name,
				Arguments: args,
			},
		}
	default:
		if itemType == "" {
			return spec.Part{}
		}
		raw, err := json.Marshal(item)
		if err != nil {
			return spec.Part{}
		}
		return spec.Part{Type: itemType, Content: string(raw)}
	}
}
