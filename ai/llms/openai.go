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

var (
	statusMap = map[string]int{
		"in_progress": spec.StatusInProgress,
		"completed":   spec.StatusCompleted,
		"incomplete":  spec.StatusIncomplete,
	}
)

type OpenAI struct {
	Addr         string //"https://api.openai.com/v1/responses"
	ApiKey       string
	Version      string
	AutoBase64   bool
	ExtraHeader  map[string]string
	instructions string
	stream       bool
	model        string
	tools        []spec.ToolDef
	format       jsonschema.Value
	topP         *float64
	temperature  *float64
	maxTokens    *int
	thinking     string
}

func (llm OpenAI) Tools() []spec.ToolDef { return slices.Clone(llm.tools) }

func (llm OpenAI) WithTools(tools []spec.ToolDef) spec.LLM {
	llm.tools = slices.Clone(tools)
	return llm
}

func (llm OpenAI) WithPrompt(prompt string) spec.LLM {
	llm.instructions = prompt
	return llm
}

func (llm OpenAI) WithModel(model string) spec.LLM {
	llm.model = model
	return llm
}

func (llm OpenAI) WithStream(stream bool) spec.LLM {
	llm.stream = stream
	return llm
}

func (llm OpenAI) WithFormat(format jsonschema.Value) spec.LLM {
	llm.format = format
	return llm
}

func (llm OpenAI) WithMaxTokens(maxTokens *int) spec.LLM {
	llm.maxTokens = maxTokens
	return llm
}

func (llm OpenAI) WithTopP(topP *float64) spec.LLM {
	llm.topP = topP
	return llm
}

func (llm OpenAI) WithTemperature(temperature *float64) spec.LLM {
	llm.temperature = temperature
	return llm
}

func (llm OpenAI) WithThinking(thinking string) spec.LLM {
	llm.thinking = thinking
	return llm
}

func (llm OpenAI) Prompt() string { return llm.instructions }

func (llm OpenAI) Model() string { return llm.model }

func (llm OpenAI) Stream() bool { return llm.stream }

func (llm OpenAI) Format() jsonschema.Value {
	if llm.format == nil {
		return nil
	}
	return maps.Clone(llm.format)
}

func (llm OpenAI) MaxTokens() *int {
	if llm.maxTokens == nil {
		return nil
	}
	value := *llm.maxTokens
	return &value
}

func (llm OpenAI) TopP() *float64 {
	if llm.topP == nil {
		return nil
	}
	value := *llm.topP
	return &value
}

func (llm OpenAI) Temperature() *float64 {
	if llm.temperature == nil {
		return nil
	}
	value := *llm.temperature
	return &value
}

func (llm OpenAI) Thinking() string { return llm.thinking }

func (llm OpenAI) Call(ctx context.Context, inputMessages []spec.Message, emitter spec.StreamEmitter) (message spec.Message, usage spec.Usage, meta map[string]any, err error) {
	var _llm spec.LLM
	switch llm.Version {
	case "response":
		_llm = response{OpenAI: llm}
	default:
		_llm = completion{OpenAI: llm}
	}
	return _llm.Call(ctx, inputMessages, emitter)
}

type response struct {
	OpenAI
}

func (llm response) Call(ctx context.Context, inputMessages []spec.Message, emitter spec.StreamEmitter) (message spec.Message, usage spec.Usage, meta map[string]any, err error) {
	if err = utils.Require(llm.Addr != "", "empty address"); err != nil {
		return
	}
	if err = utils.Require(len(inputMessages) > 0 && (inputMessages[len(inputMessages)-1].Role != spec.RoleAssistant || len(inputMessages[len(inputMessages)-1].Parts) == 0 || !inputMessages[len(inputMessages)-1].IsCompleted()), "invalid input message"); err != nil {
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
	req.Header.Set("content-type", "application/json")
	if llm.ApiKey != "" {
		req.Header.Set("authorization", "Bearer "+llm.ApiKey)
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
		err = fmt.Errorf("openai request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		return
	}
	var res map[string]any
	streamEnded := false
	incomplete := false
	if strings.Contains(resp.Header.Get("content-type"), "text/event-stream") {
		var line string
		message.Role = spec.RoleAssistant
		// partIndex 把 Responses 的 item id 和 content index 对应到这一轮 parts 的下标。事件里的 index 用后者。
		// partIndex maps a Responses item id and content index to the part's position in this turn. Emitted indexes use that position.
		partIndex := map[string]int{}
		emit := func(idx int) {
			if emitter == nil {
				return
			}
			emitter.EmitMessagePart(message.Id, message.Role, idx, message.Parts[idx])
		}
		ensure := func(itemID string, contentIndex int, part spec.Part) (int, bool) {
			key := fmt.Sprintf("%s_%d", itemID, contentIndex)
			if idx, ok := partIndex[key]; ok {
				return idx, false
			}
			message.Parts = append(message.Parts, part)
			idx := len(message.Parts) - 1
			partIndex[key] = idx
			return idx, true
		}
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
				event, _ := chunk["type"].(string)
				switch event {
				case "error":
					err = fmt.Errorf("openai response stream error: %s", data)
				case "response.failed":
					failed, _ := chunk["response"].(map[string]any)
					failure, _ := failed["error"].(map[string]any)
					err = fmt.Errorf("openai response failed: %v", failure)
				case "response.created", "response.in_progress":
				case "response.output_text.delta":
					itemID, _ := chunk["item_id"].(string)
					delta, _ := chunk["delta"].(string)
					if itemID == "" || delta == "" {
						break
					}
					if message.Id == "" {
						message.Id = itemID
					}
					contentIndex, _ := chunk["content_index"].(float64)
					idx, _ := ensure(itemID, int(contentIndex), spec.Part{
						Status: spec.StatusInProgress,
						Type:   spec.TextMessage,
					})
					message.Parts[idx].Content += delta
					message.Parts[idx].CurContPatch = delta
					emit(idx)
				case "response.function_call_arguments.delta":
					itemID, _ := chunk["item_id"].(string)
					delta, _ := chunk["delta"].(string)
					if itemID == "" || delta == "" {
						break
					}
					idx, _ := ensure(itemID, 0, spec.Part{
						Status: spec.StatusInProgress,
						Type:   spec.ToolCallMessage,
					})
					message.Parts[idx].ToolCall.Arguments += delta
					message.Parts[idx].ToolCall.CurArgPatch = delta
					emit(idx)
				case "response.output_item.added", "response.output_item.done":
					item, _ := chunk["item"].(map[string]any)
					if item == nil {
						break
					}
					itemType, _ := item["type"].(string)
					if itemType != "function_call" {
						break
					}
					itemID, _ := item["id"].(string)
					if itemID == "" {
						break
					}
					parsed := llm.partsFromOutputItem(item)
					if len(parsed) != 1 {
						break
					}
					part := parsed[0]
					statusName, _ := item["status"].(string)
					if event == "response.output_item.done" {
						part.Status = spec.StatusCompleted
						part.ToolCall.CurArgPatch = ""
					} else if statusName == "" {
						part.Status = spec.StatusInProgress
					}
					idx, created := ensure(itemID, 0, part)
					if !created {
						prev := message.Parts[idx]
						if part.ToolCall.Arguments == "" {
							part.ToolCall.Arguments = prev.ToolCall.Arguments
						}
						if event != "response.output_item.done" {
							part.ToolCall.CurArgPatch = prev.ToolCall.CurArgPatch
						}
						if part.ToolCall.Name == "" {
							part.ToolCall.Name = prev.ToolCall.Name
						}
						if part.ToolCall.Id == "" {
							part.ToolCall.Id = prev.ToolCall.Id
						}
						message.Parts[idx] = part
					}
					emit(idx)
				case "response.content_part.added":
					itemID, _ := chunk["item_id"].(string)
					if itemID == "" {
						break
					}
					if message.Id == "" {
						message.Id = itemID
					}
					partObj, _ := chunk["part"].(map[string]any)
					partType, _ := partObj["type"].(string)
					if partType != "" && partType != "output_text" && partType != "refusal" {
						break
					}
					contentIndex, _ := chunk["content_index"].(float64)
					part := spec.Part{Status: spec.StatusInProgress, Type: spec.TextMessage}
					if partType == "refusal" {
						part.Class = spec.ClassRefusal
					}
					idx, created := ensure(itemID, int(contentIndex), part)
					if created {
						emit(idx)
					}
				case "response.content_part.done":
					itemID, _ := chunk["item_id"].(string)
					contentIndex, _ := chunk["content_index"].(float64)
					idx, exist := partIndex[fmt.Sprintf("%s_%d", itemID, int(contentIndex))]
					if !exist {
						break
					}
					done, _ := chunk["part"].(map[string]any)
					text, _ := done["text"].(string)
					part := &message.Parts[idx]
					if part.Class == spec.ClassRefusal {
						part.Content, _ = done["refusal"].(string)
					} else if text != "" {
						part.Content = text
					}
					part.CurContPatch = ""
					part.Status = spec.StatusCompleted
					emit(idx)
				case "response.refusal.delta":
					itemID, _ := chunk["item_id"].(string)
					delta, _ := chunk["delta"].(string)
					contentIndex, _ := chunk["content_index"].(float64)
					if itemID == "" || delta == "" {
						break
					}
					if message.Id == "" {
						message.Id = itemID
					}
					idx, _ := ensure(itemID, int(contentIndex), spec.Part{Status: spec.StatusInProgress, Type: spec.TextMessage, Class: spec.ClassRefusal})
					message.Parts[idx].Content += delta
					message.Parts[idx].CurContPatch = delta
					emit(idx)
				case "response.refusal.done":
					itemID, _ := chunk["item_id"].(string)
					refusal, _ := chunk["refusal"].(string)
					contentIndex, _ := chunk["content_index"].(float64)
					idx, _ := ensure(itemID, int(contentIndex), spec.Part{Status: spec.StatusCompleted, Type: spec.TextMessage, Class: spec.ClassRefusal})
					message.Parts[idx].Content = refusal
					message.Parts[idx].CurContPatch = ""
					message.Parts[idx].Status = spec.StatusCompleted
					emit(idx)
				case "response.incomplete":
					res, _ = chunk["response"].(map[string]any)
					streamEnded = true
					incomplete = true
				case "response.completed":
					res, _ = chunk["response"].(map[string]any)
					streamEnded = true
				}
			} else if line != "" {
				chunk := map[string]any{}
				if err = json.Unmarshal([]byte(line), &chunk); err != nil {
					continue
				}
				_, exist := chunk["error"]
				if err = utils.Require(!exist, line); err != nil {
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				break
			}
		}
		if err == nil && (!streamEnded || res == nil) {
			err = fmt.Errorf("openai response stream ended before a terminal response event")
		}
		if res != nil {
			var parsed spec.Message
			parsed, usage, meta = llm.parseRes(res)
			if message.Id == "" {
				message.Id = parsed.Id
			}
			if incomplete || len(message.Parts) == 0 {
				message.Parts = parsed.Parts
				if message.Role == "" {
					message.Role = parsed.Role
				}
				if incomplete && emitter != nil {
					for index, part := range message.Parts {
						emitter.EmitMessagePart(message.Id, message.Role, index, part)
					}
				}
			}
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

func (llm response) buildBody(messages []spec.Message) (body map[string]any, err error) {
	input, err := llm.messagesToInput(messages)
	if err != nil {
		return
	}
	body = map[string]any{
		"input": input,
	}
	if llm.instructions != "" {
		body["instructions"] = llm.instructions
	}
	if llm.model != "" {
		body["model"] = llm.model
	}
	if llm.stream {
		body["stream"] = true
	}
	if len(llm.tools) != 0 {
		tools := []map[string]any{}
		for _, tool := range llm.tools {
			def := tool
			tools = append(tools, map[string]any{
				"type":        "function",
				"strict":      false,
				"name":        def.Name,
				"description": def.Description,
				"parameters":  def.InputSchema,
			})
		}
		body["tools"] = tools
	}
	if llm.topP != nil {
		body["top_p"] = *llm.topP
	}
	if llm.temperature != nil {
		body["temperature"] = *llm.temperature
	}
	if llm.format != nil {
		body["text"] = map[string]any{
			"format": llm.format,
		}
	}
	if llm.maxTokens != nil {
		body["max_output_tokens"] = *llm.maxTokens
	}
	if llm.thinking != "" {
		body["reasoning"] = map[string]any{"effort": llm.thinking}
	}
	return
}

func (llm response) partStatusName(part spec.Part) string {
	status := "completed"
	for name, value := range statusMap {
		if value == part.Status {
			status = name
		}
	}
	return status
}

func (llm response) messagesToInput(messages []spec.Message) (msgs []map[string]any, err error) {
	for _, m := range messages {
		if m.Role == spec.RoleTool {
			var turn []map[string]any
			turn, err = llm.toolResultItems(m)
			if err != nil {
				return
			}
			msgs = append(msgs, turn...)
			continue
		}
		var contentParts []spec.Part
		idEmitted := false
		flush := func() error {
			if len(contentParts) == 0 {
				return nil
			}
			content := make([]map[string]any, 0, len(contentParts))
			for _, part := range contentParts {
				block, blockErr := llm.inputContent(m.Role, part)
				if blockErr != nil {
					return blockErr
				}
				content = append(content, block)
			}
			inputItem := map[string]any{
				"role":    m.Role,
				"type":    "message",
				"status":  llm.partStatusName(contentParts[0]),
				"content": content,
			}
			if m.Role == spec.RoleAssistant && !idEmitted && m.Id != "" {
				inputItem["id"] = m.Id
				idEmitted = true
			}
			msgs = append(msgs, inputItem)
			contentParts = nil
			return nil
		}
		for _, part := range m.Parts {
			if part.Type == spec.ToolCallMessage {
				if err = flush(); err != nil {
					return
				}
				msgs = append(msgs, map[string]any{
					"type":      "function_call",
					"status":    llm.partStatusName(part),
					"name":      part.ToolCall.Name,
					"arguments": part.ToolCall.Arguments,
					"call_id":   part.ToolCall.Id,
				})
				continue
			}
			contentParts = append(contentParts, part)
		}
		if err = flush(); err != nil {
			return
		}
	}
	return
}

func (llm response) toolResultItems(m spec.Message) ([]map[string]any, error) {
	groups, err := m.ToolResultGroups()
	if err != nil {
		return nil, err
	}
	items := make([]map[string]any, 0, len(groups))
	for _, group := range groups {
		item := map[string]any{
			"type":    "function_call_output",
			"status":  llm.partStatusName(group[0]),
			"call_id": group[0].ToolCall.Id,
		}
		if len(group) == 1 && group[0].IsText() {
			item["output"] = group[0].Content
			items = append(items, item)
			continue
		}
		blocks := make([]map[string]any, 0, len(group))
		for _, part := range group {
			block, blockErr := llm.inputContent(spec.RoleUser, part)
			if blockErr != nil {
				return nil, blockErr
			}
			blocks = append(blocks, block)
		}
		item["output"] = blocks
		items = append(items, item)
	}
	return items, nil
}

// Chat Completions 的 format 只有 wav 和 mp3，audio/mpeg 算 mp3。
// Responses 的原始 PCM 必须带 sample_rate，这里没有这个值。
// Chat Completions format is only wav or mp3, and audio/mpeg is mp3.
// Responses raw PCM requires a sample rate, which is not available here.
func audioSubtype(subtype string) (chatFormat string, rawPCM bool) {
	switch strings.ToLower(subtype) {
	case "wav", "x-wav", "wave":
		return "wav", false
	case "mpeg", "mp3", "mpga":
		return "mp3", false
	case "pcm", "x-pcm", "l16":
		return "", true
	default:
		return "", false
	}
}

func (llm response) inputContent(role string, part spec.Part) (map[string]any, error) {
	if part.IsText() {
		part.Type = spec.TextMessage
	}
	cont := map[string]any{}
	if role == spec.RoleAssistant {
		if part.Class == spec.ClassRefusal {
			cont["type"] = "refusal"
			cont["refusal"] = part.Content
			return cont, nil
		}
		cont["type"] = "output_text"
		cont["text"] = part.Content
		return cont, nil
	}
	supported := part.Type == spec.TextMessage || part.Type == spec.ImageMessage || part.Type == spec.AudioMessage || part.Type == spec.FileMessage
	if err := utils.Requiref(supported, "unsupported message type: %s", part.Type); err != nil {
		return nil, err
	}
	switch part.Type {
	case spec.TextMessage:
		cont["type"] = "input_text"
		cont["text"] = part.Content
	case spec.ImageMessage:
		ok, _, _, _ := part.IsBase64Content()
		if !ok {
			if part.IsUrlContent() {
				if llm.AutoBase64 {
					typ, format, content, err := urlToBase64(part.Content)
					if err != nil {
						return nil, err
					}
					part.Content = fmt.Sprintf("data:%s/%s;base64,%s", typ, format, content)
				}
			} else if err := utils.Require(part.IsUrlContent(), "unsupported image content format"); err != nil {
				return nil, err
			}
		}
		cont["type"] = "input_image"
		cont["detail"] = "auto"
		cont["image_url"] = part.Content
	case spec.AudioMessage:
		ok, typ, format, data := part.IsBase64Content()
		audioURL := part.Content
		if !ok && part.IsUrlContent() && llm.AutoBase64 {
			var err error
			typ, format, data, err = urlToBase64(part.Content)
			if err != nil {
				return nil, err
			}
			if typ == "" {
				typ = "audio"
			}
			audioURL = fmt.Sprintf("data:%s/%s;base64,%s", typ, format, data)
			ok = true
		}
		if err := utils.Require(ok, "unsupported audio content format"); err != nil {
			return nil, err
		}
		if _, rawPCM := audioSubtype(format); rawPCM {
			return nil, fmt.Errorf("unsupported audio content format")
		}
		cont["type"] = "input_audio"
		cont["audio_url"] = audioURL
	case spec.FileMessage:
		cont["type"] = "input_file"
		ok := true
		if part.IsUrlContent() {
			if llm.AutoBase64 {
				typ, format, content, err := urlToBase64(part.Content)
				if err != nil {
					return nil, err
				}
				cont["file_data"] = fmt.Sprintf("data:%s/%s;base64,%s", typ, format, content)
			} else {
				cont["file_url"] = part.Content
			}
		} else if _ok, _, _, _ := part.IsBase64Content(); _ok {
			cont["file_data"] = part.Content
		} else {
			ok = false
		}
		if err := utils.Require(ok, "unsupported file content format"); err != nil {
			return nil, err
		}
	}
	return cont, nil
}

func (llm response) parseRes(res map[string]any) (message spec.Message, usage spec.Usage, meta map[string]any) {
	meta = maps.Clone(res)
	_usage, _ := meta["usage"].(map[string]any)
	ti, _ := _usage["input_tokens"].(float64)
	to, _ := _usage["output_tokens"].(float64)
	td, _ := _usage["input_tokens_details"].(map[string]any)
	tr, _ := td["cached_tokens"].(float64)
	// input_tokens 含 cached_tokens。InputTokens 不含缓存读。
	usage.InputTokens = int(ti) - int(tr)
	usage.OutputTokens = int(to)
	usage.CacheReadInputTokens = int(tr)
	message = spec.Message{Role: spec.RoleAssistant}
	output, _ := res["output"].([]any)
	for _, e := range output {
		item, _ := e.(map[string]any)
		if message.Id == "" && item["type"] == "message" {
			message.Id, _ = item["id"].(string)
		}
		message.Parts = append(message.Parts, llm.partsFromOutputItem(item)...)
	}
	return
}

func (llm response) partsFromOutputItem(item map[string]any) []spec.Part {
	itemType, _ := item["type"].(string)
	statusName, _ := item["status"].(string)
	status := statusMap[statusName]
	switch itemType {
	case "message":
		content, _ := item["content"].([]any)
		parts := make([]spec.Part, 0, len(content))
		for _, raw := range content {
			cont, _ := raw.(map[string]any)
			contType, _ := cont["type"].(string)
			if contType == "refusal" {
				refusal, _ := cont["refusal"].(string)
				parts = append(parts, spec.Part{Type: spec.TextMessage, Class: spec.ClassRefusal, Content: refusal, Status: status})
				continue
			}
			if contType != "output_text" {
				continue
			}
			text, _ := cont["text"].(string)
			parts = append(parts, spec.Part{Type: spec.TextMessage, Content: text, Status: status})
		}
		return parts
	case "function_call":
		callID, _ := item["call_id"].(string)
		name, _ := item["name"].(string)
		arguments, _ := item["arguments"].(string)
		return []spec.Part{{
			Type:   spec.ToolCallMessage,
			Status: status,
			ToolCall: spec.ToolCall{
				Id:        callID,
				Type:      itemType,
				Name:      name,
				Arguments: arguments,
			},
		}}
	default:
		return nil
	}
}

type completion struct {
	OpenAI
}

func (llm completion) Call(ctx context.Context, inputMessages []spec.Message, emitter spec.StreamEmitter) (message spec.Message, usage spec.Usage, meta map[string]any, err error) {
	if err = utils.Require(llm.Addr != "", "empty address"); err != nil {
		return
	}
	if err = utils.Require(len(inputMessages) > 0 && (inputMessages[len(inputMessages)-1].Role != spec.RoleAssistant || len(inputMessages[len(inputMessages)-1].Parts) == 0 || !inputMessages[len(inputMessages)-1].IsCompleted()), "invalid input message"); err != nil {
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
	req.Header.Set("content-type", "application/json")
	if llm.ApiKey != "" {
		req.Header.Set("authorization", "Bearer "+llm.ApiKey)
	}
	if llm.ExtraHeader != nil {
		for k, v := range llm.ExtraHeader {
			req.Header.Set(k, v)
		}
	}
	// log.Println(req)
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
		err = fmt.Errorf("openai request failed with HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
		return
	}
	var res map[string]any
	streamEnded := false
	if strings.Contains(resp.Header.Get("content-type"), "text/event-stream") {
		var line string
		tcallMap := map[string]int{}
		reader := bufio.NewReader(resp.Body)
		for {
			line, err = reader.ReadString('\n')
			line = strings.Trim(line, " \r\n")
			if after, ok := strings.CutPrefix(line, "data:"); ok {
				data := after
				data = strings.Trim(data, " \r\n")
				chunk := map[string]any{}
				if data == "[DONE]" {
					streamEnded = true
					continue
				}
				if err = json.Unmarshal([]byte(data), &chunk); err != nil {
					continue
				}
				if apiError, exists := chunk["error"]; exists {
					err = fmt.Errorf("openai chat completion stream error: %v", apiError)
					break
				}
				_usage, _ := chunk["usage"].(map[string]any)
				if _usage != nil {
					meta = chunk
					ti, _ := _usage["prompt_tokens"].(float64)
					to, _ := _usage["completion_tokens"].(float64)
					td, _ := _usage["prompt_tokens_details"].(map[string]any)
					tr, _ := td["cached_tokens"].(float64)
					// prompt_tokens 含 cached_tokens。InputTokens 不含缓存读。
					usage.InputTokens = int(ti) - int(tr)
					usage.OutputTokens = int(to)
					usage.CacheReadInputTokens = int(tr)
				}
				{
					choices, _ := chunk["choices"].([]any)
					if len(choices) == 0 {
						continue
					}
					item, _ := choices[0].(map[string]any)
					id, _ := chunk["id"].(string)
					index, _ := item["index"].(float64)
					if index > 0 {
						continue
					}
					finishReason, _ := item["finish_reason"].(string)
					delta, _ := item["delta"].(map[string]any)
					if message.Id == "" {
						message.Id = id
						message.Role = spec.RoleAssistant
					}
					turn := &message
					if delta != nil {
						tcalls, _ := delta["tool_calls"].([]any)
						// null 不会进到这里。空字符串同样不是文本段，避免占在工具调用前面。后面的文本只续末尾的普通文本，末尾不是普通文本就新开一段。
						if content, ok := delta["content"].(string); ok && content != "" {
							partIndex := len(turn.Parts) - 1
							if partIndex >= 0 && turn.Parts[partIndex].IsText() && turn.Parts[partIndex].Class != spec.ClassRefusal {
								turn.Parts[partIndex].Content += content
								turn.Parts[partIndex].CurContPatch = content
							} else {
								turn.Parts = append(turn.Parts, spec.Part{Status: spec.StatusIncomplete, Type: spec.TextMessage, Content: content, CurContPatch: content})
								partIndex = len(turn.Parts) - 1
							}
							if emitter != nil {
								emitter.EmitMessagePart(turn.Id, turn.Role, partIndex, turn.Parts[partIndex])
							}
						}
						refusal, _ := delta["refusal"].(string)
						if refusal != "" {
							refusalIndex := len(turn.Parts) - 1
							if refusalIndex < 0 || turn.Parts[refusalIndex].Class != spec.ClassRefusal {
								turn.Parts = append(turn.Parts, spec.Part{Type: spec.TextMessage, Class: spec.ClassRefusal, Status: spec.StatusIncomplete})
								refusalIndex = len(turn.Parts) - 1
							}
							turn.Parts[refusalIndex].Content += refusal
							turn.Parts[refusalIndex].CurContPatch = refusal
							if emitter != nil {
								emitter.EmitMessagePart(turn.Id, turn.Role, refusalIndex, turn.Parts[refusalIndex])
							}
						}
						for _, rawCall := range tcalls {
							call, _ := rawCall.(map[string]any)
							callIndex, _ := call["index"].(float64)
							callId, _ := call["id"].(string)
							function, _ := call["function"].(map[string]any)
							callName, _ := function["name"].(string)
							callArg, _ := function["arguments"].(string)
							key := fmt.Sprintf("%f_%f", index, callIndex)
							partIndex, exists := tcallMap[key]
							if !exists {
								turn.Parts = append(turn.Parts, spec.Part{Status: spec.StatusIncomplete, Type: spec.ToolCallMessage})
								partIndex = len(turn.Parts) - 1
								tcallMap[key] = partIndex
							}
							part := &turn.Parts[partIndex]
							if callId != "" {
								part.ToolCall.Id = callId
							}
							part.ToolCall.Name += callName
							if callType, _ := call["type"].(string); callType != "" {
								part.ToolCall.Type = callType
							}
							part.ToolCall.Arguments += callArg
							part.ToolCall.CurArgPatch = callArg
							if emitter != nil {
								emitter.EmitMessagePart(turn.Id, turn.Role, partIndex, *part)
							}
						}
					}
					if finishReason != "" {
						status := spec.StatusCompleted
						if finishReason == "length" || finishReason == "content_filter" {
							status = spec.StatusIncomplete
						}
						for i := range turn.Parts {
							turn.Parts[i].Status = status
							turn.Parts[i].CurContPatch = ""
							turn.Parts[i].ToolCall.CurArgPatch = ""
							if emitter != nil {
								emitter.EmitMessagePart(turn.Id, turn.Role, i, turn.Parts[i])
							}
						}
					}
				}
			} else if line != "" {
				chunk := map[string]any{}
				if err = json.Unmarshal([]byte(line), &chunk); err != nil {
					continue
				}
				_, exist := chunk["error"]
				if err = utils.Require(!exist, line); err != nil {
				}
			}
			if err != nil {
				if err == io.EOF {
					err = nil
				}
				break
			}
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
	if strings.Contains(resp.Header.Get("content-type"), "text/event-stream") && err == nil && !streamEnded {
		err = fmt.Errorf("openai chat completion stream ended before [DONE]")
	}
	return
}

func (llm completion) buildBody(messages []spec.Message) (body map[string]any, err error) {
	if llm.instructions != "" {
		messages = append([]spec.Message{{
			Role: spec.RoleSystem,
			Parts: []spec.Part{{
				Type:    spec.TextMessage,
				Content: llm.instructions,
			}},
		}}, messages...)
	}
	input, err := llm.messagesToInput(messages)
	if err != nil {
		return
	}
	body = map[string]any{
		"messages": input,
	}
	if llm.model != "" {
		body["model"] = llm.model
	}
	if llm.stream {
		body["stream"] = true
		body["stream_options"] = map[string]any{
			"include_usage": true,
		}
	}
	if len(llm.tools) != 0 {
		tools := []map[string]any{}
		for _, tool := range llm.tools {
			def := tool
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"strict":      false,
					"name":        def.Name,
					"description": def.Description,
					"parameters":  def.InputSchema,
				},
			})
		}
		body["tools"] = tools
	}
	if llm.topP != nil {
		body["top_p"] = *llm.topP
	}
	if llm.temperature != nil {
		body["temperature"] = *llm.temperature
	}
	if llm.format != nil {
		body["response_format"] = llm.format
	}
	if llm.maxTokens != nil {
		body["max_completion_tokens"] = *llm.maxTokens
	}
	if llm.thinking != "" {
		body["reasoning_effort"] = llm.thinking
	}
	return
}

func (llm completion) messagesToInput(messages []spec.Message) (msgs []map[string]any, err error) {
	for _, m := range messages {
		if m.Role == spec.RoleTool {
			var groups [][]spec.Part
			groups, err = m.ToolResultGroups()
			if err != nil {
				return
			}
			for _, group := range groups {
				if len(group) != 1 || !group[0].IsText() {
					err = fmt.Errorf("chat completion tool result must be one text part")
					return
				}
				msgs = append(msgs, map[string]any{
					"role":         spec.RoleTool,
					"tool_call_id": group[0].ToolCall.Id,
					"content": []map[string]any{{
						"type": "text",
						"text": group[0].Content,
					}},
				})
			}
			continue
		}
		content := make([]map[string]any, 0, len(m.Parts))
		toolCalls := make([]map[string]any, 0)
		var refusal string
		sawRefusal := false
		for _, part := range m.Parts {
			if part.Type == spec.ToolCallMessage {
				toolCalls = append(toolCalls, map[string]any{
					"type": "function",
					"id":   part.ToolCall.Id,
					"function": map[string]any{
						"arguments": part.ToolCall.Arguments,
						"name":      part.ToolCall.Name,
					},
				})
				continue
			}
			// Chat Completions 的拒绝在消息的 refusal 字段，不进 content。
			// A Chat Completions refusal is the message refusal field, not a content part.
			if m.Role == spec.RoleAssistant && part.Class == spec.ClassRefusal {
				refusal += part.Content
				sawRefusal = true
				continue
			}
			block, blockErr := llm.inputContent(m.Role, part)
			if blockErr != nil {
				err = blockErr
				return
			}
			content = append(content, block)
		}
		msg := map[string]any{"role": m.Role}
		if len(content) > 0 {
			msg["content"] = content
		}
		if sawRefusal {
			msg["refusal"] = refusal
		}
		if len(toolCalls) > 0 {
			msg["tool_calls"] = toolCalls
		}
		msgs = append(msgs, msg)
	}
	return
}

func (llm completion) inputContent(role string, part spec.Part) (map[string]any, error) {
	if part.IsText() {
		part.Type = spec.TextMessage
	}
	if part.Type == spec.FileMessage {
		return nil, fmt.Errorf("file input is not supported by chat completions")
	}
	cont := map[string]any{}
	if role == spec.RoleAssistant {
		if err := utils.Requiref(part.IsText(), "unsupported assistant message type: %s", part.Type); err != nil {
			return nil, err
		}
		return map[string]any{"type": "text", "text": part.Content}, nil
	}
	supported := part.Type == spec.TextMessage || part.Type == spec.ImageMessage || part.Type == spec.AudioMessage
	if err := utils.Requiref(supported, "unsupported message type: %s", part.Type); err != nil {
		return nil, err
	}
	switch part.Type {
	case spec.TextMessage:
		cont["type"] = "text"
		cont["text"] = part.Content
	case spec.ImageMessage:
		ok, _, _, _ := part.IsBase64Content()
		if !ok {
			if part.IsUrlContent() {
				if llm.AutoBase64 {
					typ, format, content, err := urlToBase64(part.Content)
					if err != nil {
						return nil, err
					}
					part.Content = fmt.Sprintf("data:%s/%s;base64,%s", typ, format, content)
				}
			} else if err := utils.Require(part.IsUrlContent(), "unsupported image content format"); err != nil {
				return nil, err
			}
		}
		cont["type"] = "image_url"
		cont["image_url"] = map[string]any{"url": part.Content}
	case spec.AudioMessage:
		ok, _, format, data := part.IsBase64Content()
		if !ok && part.IsUrlContent() && llm.AutoBase64 {
			var err error
			_, format, data, err = urlToBase64(part.Content)
			if err != nil {
				return nil, err
			}
			ok = true
		}
		if err := utils.Require(ok, "unsupported audio content format"); err != nil {
			return nil, err
		}
		format, _ = audioSubtype(format)
		if format == "" {
			return nil, fmt.Errorf("unsupported audio content format")
		}
		cont["type"] = "input_audio"
		cont["input_audio"] = map[string]any{
			"data":   data,
			"format": format,
		}
	}
	return cont, nil
}

func (llm completion) parseRes(res map[string]any) (message spec.Message, usage spec.Usage, meta map[string]any) {
	meta = maps.Clone(res)
	_usage, _ := meta["usage"].(map[string]any)
	ti, _ := _usage["prompt_tokens"].(float64)
	to, _ := _usage["completion_tokens"].(float64)
	td, _ := _usage["prompt_tokens_details"].(map[string]any)
	tr, _ := td["cached_tokens"].(float64)
	// prompt_tokens 含 cached_tokens。InputTokens 不含缓存读。
	usage.InputTokens = int(ti) - int(tr)
	usage.OutputTokens = int(to)
	usage.CacheReadInputTokens = int(tr)
	id, _ := res["id"].(string)
	output, _ := res["choices"].([]any)
	if len(output) == 0 {
		return
	}
	item, _ := output[0].(map[string]any)
	message = llm.completionChoiceMessage(item)
	message.Id = id
	return
}

func (llm completion) completionChoiceMessage(item map[string]any) spec.Message {
	msg, _ := item["message"].(map[string]any)
	cont, _ := msg["content"].(string)
	refusal, _ := msg["refusal"].(string)
	finishReason, _ := item["finish_reason"].(string)
	if finishReason == "" {
		finishReason, _ = msg["finish_reason"].(string)
	}
	status := spec.StatusCompleted
	if finishReason == "length" || finishReason == "content_filter" {
		status = spec.StatusIncomplete
	}
	message := spec.Message{Role: spec.RoleAssistant}
	tcalls, _ := msg["tool_calls"].([]any)
	if cont != "" || (tcalls == nil && refusal == "") {
		message.Parts = append(message.Parts, spec.Part{Type: spec.TextMessage, Content: cont, Status: status})
	}
	if refusal != "" {
		message.Parts = append(message.Parts, spec.Part{Type: spec.TextMessage, Class: spec.ClassRefusal, Content: refusal, Status: status})
	}
	for _, e := range tcalls {
		call, _ := e.(map[string]any)
		function, _ := call["function"].(map[string]any)
		name, _ := function["name"].(string)
		arguments, _ := function["arguments"].(string)
		id, _ := call["id"].(string)
		typ, _ := call["type"].(string)
		message.Parts = append(message.Parts, spec.Part{
			Type:   spec.ToolCallMessage,
			Status: status,
			ToolCall: spec.ToolCall{
				Id:        id,
				Type:      typ,
				Name:      name,
				Arguments: arguments,
			},
		})
	}
	return message
}
