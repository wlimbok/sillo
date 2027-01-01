package example

import (
	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/action"
	"github.com/wlimbok/sillo/builtin/base"
	"github.com/wlimbok/sillo/graph"
)

func NewWebFetchComponentFactory() graph.ComponentFactory {
	return func() (*graph.Component, error) {
		return NewWebFetchComponent(), nil
	}
}

// NewWebFetchComponent 以 GET 读取 arguments 里的 url，把状态码和响应正文作为一段文本放进 parts。
// NewWebFetchComponent reads the url in arguments with GET and returns the status code and response body as one text part in parts.
//
// arguments 必须是 JSON 对象字符串，且含有字符串字段 url。缺字段、类型不对或不是 JSON 时节点失败。空白 url 和网络错误也失败。文本第一行是状态码，后面是正文。
// arguments must be a JSON object string with a string field url. A missing field, a wrong type, or invalid JSON fails the node. A blank url and a network error also fail. The first line of the text is the status code, and the body follows.
//
// 调用方从 promise 的 result 读取 parts。
// Callers read parts from the promise result.
func NewWebFetchComponent() *graph.Component {
	const (
		entry       = "fetch"
		checkArgs   = "checkArguments"
		parse       = "parse"
		getURL      = "url"
		checkURL    = "checkURL"
		request     = "request"
		statusText  = "statusText"
		statusLine  = "statusLine"
		newline     = "newline"
		content     = "content"
		partType    = "partType"
		part        = "part"
		emptyParts  = "emptyParts"
		partsAppend = "partsAppend"
		partsOut    = "parts"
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
			Next: []string{parse},
			Keymaps: map[string]map[string]string{
				parse: {"result": "value"},
			},
		}).
		AddActor(parse, base.ParseJSON{}, &graph.NodeOptions{
			Next: []string{getURL},
			Keymaps: map[string]map[string]string{
				getURL: {"result": "object"},
			},
		}).
		AddActor(getURL, base.ObjectGetField{Key: "url"}, &graph.NodeOptions{
			Next: []string{checkURL},
			Keymaps: map[string]map[string]string{
				checkURL: {"result": "value"},
			},
		}).
		AddActor(checkURL, base.RequireString{}, &graph.NodeOptions{
			Next: []string{request},
			Keymaps: map[string]map[string]string{
				request: {"result": "url"},
			},
		}).
		AddActor(request, action.HTTPRequest{Method: "GET"}, &graph.NodeOptions{
			Next: []string{statusText},
			Keymaps: map[string]map[string]string{
				statusText: {"status": "value"},
				content:    {"body": "right", "status": "", "headers": ""},
			},
		}).
		AddActor(statusText, base.StringFromNumber{}, &graph.NodeOptions{
			Next: []string{statusLine},
			Keymaps: map[string]map[string]string{
				statusLine: {"result": "left"},
			},
		}).
		AddActor(newline, base.Const{Value: "\n"}, &graph.NodeOptions{
			Keymaps: map[string]map[string]string{
				statusLine: {"value": "right"},
			},
		}).
		AddActor(statusLine, base.StringConcat{}, &graph.NodeOptions{
			Next: []string{content},
			Keymaps: map[string]map[string]string{
				content: {"result": "left"},
			},
		}).
		AddActor(content, base.StringConcat{}, &graph.NodeOptions{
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
