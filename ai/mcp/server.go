package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
)

// Server 包装一个已经连上的 server。它不建立连接。
// List 是 spec.ToolDefsGetter。Call 用工具名和参数字符串调用，返回这次的结果。arguments 原样交给 Call，不在这里解析。
// List 没有时，Tools 返回 nil。定义是 nil 或空时返回空 map。名字为空的项跳过。同名时后出现的留下。
// Call 没有时，这次调用得到一段文本错误。IsError 为真且没有内容时也是一段文本错误。已经有内容时返回这些内容，不另加错误前缀。
// StructuredContent 只在没有内容时写成一段 JSON 文本。null 不当成内容。
// List 和 Call 会被多个 Agent frame 并发调用，由调用方保证安全。返回的 Tool 不保存调用状态。
// Server wraps a server that is already connected. It does not open the connection.
// List is a spec.ToolDefsGetter. Call invokes a tool with its name and argument string, and returns that call's result. arguments is passed to Call unchanged and is not parsed here.
// Tools returns nil when List is missing. Nil or empty definitions return an empty map. An empty name is skipped. The same name keeps the later tool.
// A missing Call becomes one text error. IsError with no content is also one text error. Content already present is returned without an added error prefix.
// StructuredContent is written as one JSON text part only when there is no content. null is not content.
// List and Call may run concurrently across agent frames, and the caller makes that safe. The returned Tool keeps no call state.
type Server struct {
	List spec.ToolDefsGetter
	Call func(ctx context.Context, name, arguments string) Result
}

// Result 是一次调用的结果。
// Result is one call's result.
type Result struct {
	Content           []Content       `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent,omitempty"`
	IsError           bool            `json:"isError,omitempty"`
}

// Content 是结果里的一段。不同内容使用其中一部分字段。
// Content is one piece of a result. Each kind of content uses some of these fields.
type Content struct {
	Type        string    `json:"type"`
	Text        string    `json:"text,omitempty"`
	Data        string    `json:"data,omitempty"`
	MimeType    string    `json:"mimeType,omitempty"`
	Resource    *Resource `json:"resource,omitempty"`
	URI         string    `json:"uri,omitempty"`
	Name        string    `json:"name,omitempty"`
	Title       string    `json:"title,omitempty"`
	Description string    `json:"description,omitempty"`
}

// Resource 是嵌在内容里的资源。有文本时用文本，否则用二进制。
// Resource is a resource embedded in content. Text is used when present, and binary data otherwise.
type Resource struct {
	URI      string `json:"uri,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
	Text     string `json:"text,omitempty"`
	Blob     string `json:"blob,omitempty"`
}

// Tools 列出这个 server 的工具并收成工具表。
// Tools lists this server's tools and turns them into a tool table.
func (s Server) Tools() map[string]spec.Tool {
	if s.List == nil {
		return nil
	}
	defs := s.List()
	if defs == nil {
		defs = []spec.ToolDef{}
	}
	return defsToTools(defs, s.Call)
}

// Servers 按顺序合并多个 server 的工具表。没有 List 的 server 跳过。一个都没有 List 时返回 nil。同名时后出现的留下。
// Servers merges the tool tables of servers in order. A server without List is skipped. When none has List, the result is nil. The same name keeps the later tool.
func Servers(list ...Server) map[string]spec.Tool {
	out := make(map[string]spec.Tool)
	listed := false
	for _, server := range list {
		table := server.Tools()
		if table == nil {
			continue
		}
		listed = true
		for name, item := range table {
			out[name] = item
		}
	}
	if !listed {
		return nil
	}
	return out
}

type callFunc func(ctx context.Context, name, arguments string) Result

func defsToTools(defs []spec.ToolDef, call callFunc) map[string]spec.Tool {
	if defs == nil {
		return nil
	}
	out := make(map[string]spec.Tool, len(defs))
	for _, def := range defs {
		if def.Name == "" {
			continue
		}
		out[def.Name] = tool{def: def, call: call}
	}
	return out
}

type tool struct {
	def  spec.ToolDef
	call callFunc
}

func (item tool) Def() spec.ToolDef {
	return item.def
}

func (item tool) Call(ctx context.Context, input string) []spec.Part {
	if item.call == nil {
		return callError(fmt.Errorf("tool is not callable"))
	}
	result := item.call(ctx, item.def.Name, input)
	parts := resultParts(result)
	if len(parts) == 0 && result.IsError {
		return callError(fmt.Errorf("tool call failed"))
	}
	return parts
}

func resultParts(result Result) []spec.Part {
	parts := make([]spec.Part, 0, len(result.Content))
	for _, block := range result.Content {
		parts = append(parts, contentPart(block)...)
	}
	if len(parts) > 0 || !hasStructured(result.StructuredContent) {
		return parts
	}
	return textParts(string(result.StructuredContent))
}

func contentPart(block Content) []spec.Part {
	switch block.Type {
	case "text":
		return textParts(block.Text)
	case "image":
		if block.Data == "" {
			return textParts("error: image has no data")
		}
		return []spec.Part{{Type: spec.ImageMessage, Content: dataURL(block.MimeType, block.Data)}}
	case "audio":
		if block.Data == "" {
			return textParts("error: audio has no data")
		}
		return []spec.Part{{Type: spec.AudioMessage, Content: dataURL(block.MimeType, block.Data)}}
	case "resource":
		return resourcePart(block.Resource)
	case "resource_link":
		return textParts(resourceLink(block))
	default:
		if block.Text != "" {
			return textParts(block.Text)
		}
		kind := block.Type
		if kind == "" {
			kind = "empty"
		}
		return textParts("unsupported content: " + kind)
	}
}

func resourcePart(resource *Resource) []spec.Part {
	if resource == nil {
		return textParts("error: resource is missing")
	}
	if resource.Text != "" || resource.Blob == "" {
		if resource.Text != "" {
			return textParts(resource.Text)
		}
		if resource.URI != "" {
			return textParts(resource.URI)
		}
		return textParts("error: resource has no data")
	}
	return []spec.Part{{Type: blobType(resource.MimeType), Content: dataURL(resource.MimeType, resource.Blob)}}
}

func resourceLink(block Content) string {
	lines := make([]string, 0, 5)
	for _, line := range []string{block.URI, block.Name, block.Title, block.MimeType, block.Description} {
		if line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return "resource link"
	}
	return strings.Join(lines, "\n")
}

func blobType(mimeType string) string {
	media := mimeType
	if parsed, _, err := mime.ParseMediaType(mimeType); err == nil {
		media = parsed
	}
	switch {
	case strings.HasPrefix(media, "image/"):
		return spec.ImageMessage
	case strings.HasPrefix(media, "audio/"):
		return spec.AudioMessage
	case strings.HasPrefix(media, "video/"):
		return spec.VideoMessage
	default:
		return spec.FileMessage
	}
}

func dataURL(mimeType, data string) string {
	if strings.HasPrefix(data, "data:") {
		return data
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	return "data:" + mimeType + ";base64," + data
}

func hasStructured(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func callError(err error) []spec.Part {
	return textParts("error: " + err.Error())
}

func textParts(content string) []spec.Part {
	return []spec.Part{{Type: spec.TextMessage, Content: content}}
}
