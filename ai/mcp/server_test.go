package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
)

func TestServerToolsUsesListAndCall(t *testing.T) {
	var gotName, gotArgs string
	server := Server{
		List: func() []spec.ToolDef {
			return []spec.ToolDef{
				{Name: "", Description: "skip"},
				{Name: "lookup", Description: "Look up a record", InputSchema: map[string]any{"type": "object", "properties": map[string]any{"q": map[string]any{"type": "string"}}, "required": []any{"q"}}},
				{Name: "lookup", Description: "Later definition", InputSchema: map[string]any{"type": "object"}},
			}
		},
		Call: func(ctx context.Context, name, arguments string) Result {
			if ctx == nil {
				t.Fatal("ctx is nil")
			}
			gotName, gotArgs = name, arguments
			return Result{Content: []Content{{Type: "text", Text: "found"}}}
		},
	}
	table := server.Tools()
	if len(table) != 1 {
		t.Fatalf("table: %#v", table)
	}
	item := table["lookup"]
	def := item.Def()
	if def.Name != "lookup" || def.Description != "Later definition" || def.InputSchema["type"] != "object" {
		t.Fatalf("def: %#v", def)
	}
	parts := item.Call(context.Background(), `{"q":"a"}`)
	if gotName != "lookup" || gotArgs != `{"q":"a"}` || len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != "found" {
		t.Fatalf("call: name=%s args=%s parts=%#v", gotName, gotArgs, parts)
	}
	if (Server{}).Tools() != nil {
		t.Fatal("missing List returned a table")
	}
	if table := (Server{List: func() []spec.ToolDef { return nil }}).Tools(); table == nil || len(table) != 0 {
		t.Fatalf("nil defs: %#v", table)
	}
	if table := (Server{List: func() []spec.ToolDef { return []spec.ToolDef{} }}).Tools(); table == nil || len(table) != 0 {
		t.Fatalf("empty defs: %#v", table)
	}
}

func TestServerCallConvertsContent(t *testing.T) {
	item := Server{
		List: func() []spec.ToolDef {
			return []spec.ToolDef{{Name: "show"}}
		},
		Call: func(context.Context, string, string) Result {
			return Result{Content: []Content{
				{Type: "text", Text: "hello"},
				{Type: "image", Data: "aGk=", MimeType: "image/png"},
				{Type: "audio", Data: "data:audio/wav;base64,QQ==", MimeType: "audio/wav"},
				{Type: "image"},
				{Type: "resource", Resource: &Resource{URI: "file:///note", MimeType: "text/plain", Text: "note"}},
				{Type: "resource", Resource: &Resource{URI: "file:///pic", MimeType: "image/jpeg", Blob: "ZmY="}},
				{Type: "resource", Resource: &Resource{URI: "file:///doc", MimeType: "application/pdf", Blob: "JVBERg=="}},
				{Type: "resource", Resource: &Resource{URI: "file:///empty"}},
				{Type: "resource"},
				{Type: "resource_link", URI: "file:///link", Name: "link", Title: "A link", MimeType: "text/plain", Description: "outside"},
				{Type: "widget", Text: "kept"},
				{Type: "widget"},
			}}
		},
	}.Tools()["show"]
	parts := item.Call(context.Background(), "{}")
	want := []spec.Part{
		{Type: spec.TextMessage, Content: "hello"},
		{Type: spec.ImageMessage, Content: "data:image/png;base64,aGk="},
		{Type: spec.AudioMessage, Content: "data:audio/wav;base64,QQ=="},
		{Type: spec.TextMessage, Content: "error: image has no data"},
		{Type: spec.TextMessage, Content: "note"},
		{Type: spec.ImageMessage, Content: "data:image/jpeg;base64,ZmY="},
		{Type: spec.FileMessage, Content: "data:application/pdf;base64,JVBERg=="},
		{Type: spec.TextMessage, Content: "file:///empty"},
		{Type: spec.TextMessage, Content: "error: resource is missing"},
		{Type: spec.TextMessage, Content: "file:///link\nlink\nA link\ntext/plain\noutside"},
		{Type: spec.TextMessage, Content: "kept"},
		{Type: spec.TextMessage, Content: "unsupported content: widget"},
	}
	if len(parts) != len(want) {
		t.Fatalf("parts: %#v", parts)
	}
	for i := range want {
		if parts[i].Type != want[i].Type || parts[i].Content != want[i].Content {
			t.Fatalf("part %d: got %#v want %#v", i, parts[i], want[i])
		}
	}
}

func TestServerCallReportsFailureAsText(t *testing.T) {
	call := func(result Result) []spec.Part {
		t.Helper()
		return Server{
			List: func() []spec.ToolDef {
				return []spec.ToolDef{{Name: "tool"}}
			},
			Call: func(context.Context, string, string) Result {
				return result
			},
		}.Tools()["tool"].Call(context.Background(), "")
	}
	if parts := call(Result{IsError: true, Content: []Content{{Type: "text", Text: "missing q"}}}); len(parts) != 1 || parts[0].Content != "missing q" {
		t.Fatalf("tool error content: %#v", parts)
	}
	if parts := call(Result{IsError: true}); len(parts) != 1 || parts[0].Content != "error: tool call failed" {
		t.Fatalf("empty tool error: %#v", parts)
	}
	if parts := call(Result{StructuredContent: json.RawMessage(`{"ok":true}`)}); len(parts) != 1 || parts[0].Type != spec.TextMessage || parts[0].Content != `{"ok":true}` {
		t.Fatalf("structured: %#v", parts)
	}
	if parts := call(Result{Content: []Content{{Type: "text", Text: "shown"}}, StructuredContent: json.RawMessage(`{"ok":true}`)}); len(parts) != 1 || parts[0].Content != "shown" {
		t.Fatalf("structured with content: %#v", parts)
	}
	parts := Server{
		List: func() []spec.ToolDef {
			return []spec.ToolDef{{Name: "none"}}
		},
	}.Tools()["none"].Call(context.Background(), "")
	if len(parts) != 1 || parts[0].Content != "error: tool is not callable" {
		t.Fatalf("nil call: %#v", parts)
	}
}

func TestServersMergesListedTables(t *testing.T) {
	up := Server{List: func() []spec.ToolDef {
		return []spec.ToolDef{{Name: "one", Description: "first"}, {Name: "shared", Description: "old"}}
	}}
	missing := Server{}
	next := Server{List: func() []spec.ToolDef {
		return []spec.ToolDef{{Name: "shared", Description: "new"}, {Name: "two"}}
	}}
	table := Servers(up, missing, next)
	if len(table) != 3 || table["shared"].Def().Description != "new" || table["one"] == nil || table["two"] == nil {
		t.Fatalf("merged: %#v", table)
	}
	if Servers(missing) != nil {
		t.Fatal("server without List returned a table")
	}
	empty := Server{List: func() []spec.ToolDef { return []spec.ToolDef{} }}
	if table := Servers(missing, empty); table == nil || len(table) != 0 {
		t.Fatalf("empty listed server: %#v", table)
	}
}
