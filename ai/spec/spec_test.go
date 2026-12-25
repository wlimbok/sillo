package spec

import (
	"testing"

	"github.com/wlimbok/sillo/objects"
)

type recordedEvent struct {
	name string
	data map[string]*objects.Value
}

type recordingEventEmitter struct {
	events []recordedEvent
}

func (e *recordingEventEmitter) EmitEvent(name string, data map[string]*objects.Value) {
	e.events = append(e.events, recordedEvent{name: name, data: data})
}

func TestNewStreamEmitterAdaptsPartsAndEvents(t *testing.T) {
	sink := &recordingEventEmitter{}
	emitter := NewStreamEmitter(sink, "")
	part := Part{Type: TextMessage, Content: "hello", Class: ClassReasoning, Signature: "sig-1"}
	emitter.EmitMessagePart("message", RoleAssistant, 0, part)
	emitter.EmitEvent("progress", map[string]*objects.Value{"step": objects.NewValue(1)})
	NewStreamEmitter(sink, "reply").EmitMessagePart("message", RoleAssistant, 1, part)

	if len(sink.events) != 3 {
		t.Fatalf("unexpected event count: %d", len(sink.events))
	}
	event := sink.events[0]
	got := objects.ValueTo[Part](event.data["part"])
	if event.name != MessageStreamEvent || objects.ValueTo[string](event.data["id"]) != "message" || objects.ValueTo[string](event.data["role"]) != RoleAssistant || objects.ValueTo[int](event.data["index"]) != 0 || got.Content != part.Content || got.Class != part.Class || got.Signature != part.Signature {
		t.Fatalf("unexpected part event: %#v", event)
	}
	if event := sink.events[1]; event.name != "progress" || objects.ValueTo[int](event.data["step"]) != 1 {
		t.Fatalf("unexpected forwarded event: %#v", event)
	}
	if event := sink.events[2]; event.name != "reply" || objects.ValueTo[int](event.data["index"]) != 1 {
		t.Fatalf("unexpected named part event: %#v", event)
	}
	if NewStreamEmitter(nil, "reply") != nil {
		t.Fatal("nil event emitter should produce nil stream emitter")
	}
}

func TestMessageIsCompleted(t *testing.T) {
	for _, test := range []struct {
		name    string
		message Message
		want    bool
	}{
		{name: "completed assistant", message: Message{Role: RoleAssistant, Parts: []Part{{Status: StatusCompleted}}}, want: true},
		{name: "incomplete part", message: Message{Role: RoleAssistant, Parts: []Part{{Status: StatusIncomplete}}}},
		{name: "empty assistant", message: Message{Role: RoleAssistant}, want: true},
		{name: "user message", message: Message{Role: RoleUser, Parts: []Part{{Status: StatusCompleted}}}, want: true},
		{name: "mixed part statuses", message: Message{Role: RoleTool, Parts: []Part{{Status: StatusCompleted}, {Status: StatusInProgress}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.message.IsCompleted(); got != test.want {
				t.Fatalf("IsCompleted() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestMessageToolResultGroups(t *testing.T) {
	message := Message{Role: RoleTool, Parts: []Part{
		{Content: "one-a", ToolCall: ToolCall{Id: "call-1"}},
		{Content: "one-b", ToolCall: ToolCall{Id: "call-1"}},
		{Type: ToolCallMessage, Content: "two", ToolCall: ToolCall{Id: "call-2"}},
		{Content: "one-again", ToolCall: ToolCall{Id: "call-1"}},
	}}
	groups, err := message.ToolResultGroups()
	if err != nil {
		t.Fatalf("group tool results: %v", err)
	}
	if len(groups) != 2 || len(groups[0]) != 3 || len(groups[1]) != 1 || groups[0][2].Content != "one-again" || groups[1][0].Content != "two" {
		t.Fatalf("unexpected tool result groups: %#v", groups)
	}
}

func TestMessageToolResultGroupsRejectsEmptyMessage(t *testing.T) {
	if _, err := (Message{Role: RoleTool}).ToolResultGroups(); err == nil {
		t.Fatal("empty tool result message should fail")
	}
}

func TestMessageToolResultGroupsRejectsInvalidParts(t *testing.T) {
	for _, message := range []Message{
		{Role: RoleUser, Parts: []Part{{Content: "one", ToolCall: ToolCall{Id: "call-1"}}}},
		{Role: RoleTool, Parts: []Part{{Content: "missing id"}}},
	} {
		if _, err := message.ToolResultGroups(); err == nil {
			t.Fatalf("ToolResultGroups() should reject %#v", message)
		}
	}
}

func TestPartIsText(t *testing.T) {
	for _, test := range []struct {
		typeName string
		want     bool
	}{
		{typeName: "", want: true},
		{typeName: TextMessage, want: true},
		{typeName: ImageMessage},
	} {
		if got := (Part{Type: test.typeName}).IsText(); got != test.want {
			t.Fatalf("Part{Type: %q}.IsText() = %t, want %t", test.typeName, got, test.want)
		}
	}
}

func TestPartIsBase64ContentParsesMediaTypeParameters(t *testing.T) {
	ok, typ, format, content := (&Part{
		Content: "data:text/plain;charset=utf-8;base64,SGVsbG8=",
	}).IsBase64Content()
	if !ok {
		t.Fatal("expected base64 content")
	}
	if typ != "text" {
		t.Fatalf("unexpected type: %q", typ)
	}
	if format != "plain" {
		t.Fatalf("unexpected format: %q", format)
	}
	if content != "SGVsbG8=" {
		t.Fatalf("unexpected content: %q", content)
	}
}
