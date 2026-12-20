package ai

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestToolDefFromObject(t *testing.T) {
	inputSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{"type": "string"},
		},
	}
	output, err := (ToolDefFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(map[string]any{
			"name":        "search",
			"description": "Search the web",
			"inputSchema": inputSchema,
			"cache":       true,
		}),
	})
	if err != nil {
		t.Fatalf("convert object to ToolDef: %v", err)
	}
	definition := objects.ValueTo[spec.ToolDef](output["toolDef"])
	if definition.Name != "search" || definition.Description != "Search the web" || !definition.Cache {
		t.Fatalf("unexpected ToolDef: %#v", definition)
	}
	if definition.InputSchema["type"] != "object" {
		t.Fatalf("unexpected ToolDef input schema: %#v", definition.InputSchema)
	}
}

func TestToolDefsFromObjects(t *testing.T) {
	output, err := (ToolDefsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue([]map[string]any{{
			"name":        "search",
			"description": "Search the web",
			"inputSchema": map[string]any{"type": "object"},
		}}),
	})
	if err != nil {
		t.Fatalf("convert objects to ToolDefs: %v", err)
	}
	definitions := objects.ValueTo[[]spec.ToolDef](output["toolDefs"])
	if len(definitions) != 1 || definitions[0].Name != "search" {
		t.Fatalf("unexpected ToolDefs: %#v", definitions)
	}
}

func TestToolDefsFromObjectsRejectsInvalidItem(t *testing.T) {
	_, err := (ToolDefsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue([]map[string]any{{
			"description": "Search", "inputSchema": map[string]any{},
		}}),
	})
	if err == nil || !strings.Contains(err.Error(), "object 0") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestToolDefFromObjectRejectsInvalidDefinition(t *testing.T) {
	for name, object := range map[string]map[string]any{
		"missing name": {
			"description": "Search", "inputSchema": map[string]any{},
		},
		"missing description": {
			"name": "search", "inputSchema": map[string]any{},
		},
		"invalid input schema": {
			"name": "search", "description": "Search", "inputSchema": "object",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := (ToolDefFromObject{}).Perform(context.Background(), map[string]*objects.Value{
				objectKey: objects.NewValue(object),
			}); err == nil {
				t.Fatal("invalid ToolDef object accepted")
			}
		})
	}
}

func TestMessageObjectConversionSingleRoundTrip(t *testing.T) {
	input := map[string]any{
		"id":   "call",
		"role": spec.RoleAssistant,
		"parts": []any{
			map[string]any{
				"type":    spec.ToolCallMessage,
				"status":  spec.StatusCompleted,
				"content": "lookup",
				"toolCall": map[string]any{
					"id": "tool-call", "name": "lookup", "arguments": "{}",
				},
			},
			map[string]any{
				"type":      spec.TextMessage,
				"content":   "reasoning",
				"class":     spec.ClassReasoning,
				"signature": "sig-1",
			},
		},
	}
	messageOutput, err := (MessageFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert object to message: %v", err)
	}
	message := objects.ValueTo[spec.Message](messageOutput[messageKey])
	if len(message.Parts) != 2 || message.Parts[0].ToolCall.Id != "tool-call" || message.Parts[0].ToolCall.Name != "lookup" || message.Parts[1].Class != spec.ClassReasoning || message.Parts[1].Signature != "sig-1" {
		t.Fatalf("unexpected converted message: %#v", message)
	}
	objectOutput, err := (ObjectFromMessage{}).Perform(context.Background(), messageOutput)
	if err != nil {
		t.Fatalf("convert message to object: %v", err)
	}
	roundTrip, err := (MessageFromObject{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip object: %v", err)
	}
	if got := objects.ValueTo[spec.Message](roundTrip[messageKey]); !reflect.DeepEqual(got, message) {
		t.Fatalf("single message round trip changed value: got=%#v want=%#v", got, message)
	}
}

func TestMessageFromObjectReadsStructPart(t *testing.T) {
	input := map[string]any{
		"role": spec.RoleAssistant,
		"parts": []any{spec.Part{
			Type:      spec.TextMessage,
			Content:   "hi",
			Class:     spec.ClassReasoning,
			Signature: "sig",
			ToolCall:  spec.ToolCall{Id: "c1", Name: "lookup", Arguments: "{}"},
		}},
	}
	output, err := (MessageFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert struct part: %v", err)
	}
	message := objects.ValueTo[spec.Message](output[messageKey])
	part := message.Parts[0]
	if message.Role != spec.RoleAssistant || part.Content != "hi" || part.Class != spec.ClassReasoning || part.Signature != "sig" || part.ToolCall.Id != "c1" || part.ToolCall.Name != "lookup" {
		t.Fatalf("struct part: %#v", message)
	}
}

func TestMessageObjectConversionRoundTrip(t *testing.T) {
	input := []map[string]any{{
		"id":   "call",
		"role": spec.RoleAssistant,
		"parts": []any{
			map[string]any{
				"type":    spec.ToolCallMessage,
				"status":  spec.StatusCompleted,
				"content": "lookup",
				"toolCall": map[string]any{
					"id": "tool-call", "name": "lookup", "arguments": "{}",
				},
			},
			map[string]any{
				"type":      spec.TextMessage,
				"content":   "reasoning",
				"class":     spec.ClassReasoning,
				"signature": "sig-1",
			},
		},
	}}
	messageOutput, err := (MessagesFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert objects to messages: %v", err)
	}
	messages, err := objects.RequireValue[[]spec.Message](messageOutput[messagesKey])
	if err != nil {
		t.Fatalf("read converted messages: %v", err)
	}
	if len(messages) != 1 || len(messages[0].Parts) != 2 || messages[0].Parts[0].ToolCall.Id != "tool-call" || messages[0].Parts[0].ToolCall.Name != "lookup" || messages[0].Parts[1].Class != spec.ClassReasoning || messages[0].Parts[1].Signature != "sig-1" {
		t.Fatalf("unexpected converted messages: %#v", messages)
	}

	objectOutput, err := (ObjectsFromMessages{}).Perform(context.Background(), messageOutput)
	if err != nil {
		t.Fatalf("convert messages to objects: %v", err)
	}
	roundTrip, err := (MessagesFromObjects{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip objects: %v", err)
	}
	if got := objects.ValueTo[[]spec.Message](roundTrip[messagesKey]); !reflect.DeepEqual(got, messages) {
		t.Fatalf("message round trip changed value: got=%#v want=%#v", got, messages)
	}
}

func TestMessagesFromObjectsRejectsInvalidMessage(t *testing.T) {
	_, err := (MessagesFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue([]any{"invalid"}),
	})
	if err == nil {
		t.Fatal("invalid message object accepted")
	}
}

func TestPartObjectConversionRoundTrip(t *testing.T) {
	input := map[string]any{
		"type":           spec.TextMessage,
		"content":        "done",
		"class":          spec.ClassReasoning,
		"signature":      "sig-1",
		"status":         spec.StatusIncomplete,
		"cache":          true,
		"curContPatch":   "c",
		"curReasonPatch": "r",
		"toolCall": map[string]any{
			"id": "call", "type": "function", "name": "lookup", "arguments": "{}", "curArgPatch": "p",
		},
	}
	partOutput, err := (PartFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert object to part: %v", err)
	}
	part := objects.ValueTo[spec.Part](partOutput[partKey])
	if part.Content != "done" || part.Status != spec.StatusIncomplete || part.ToolCall.Id != "call" || part.ToolCall.Name != "lookup" || part.Class != spec.ClassReasoning {
		t.Fatalf("unexpected part: %#v", part)
	}
	objectOutput, err := (ObjectFromPart{}).Perform(context.Background(), partOutput)
	if err != nil {
		t.Fatalf("convert part to object: %v", err)
	}
	roundTrip, err := (PartFromObject{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip object: %v", err)
	}
	if got := objects.ValueTo[spec.Part](roundTrip[partKey]); !reflect.DeepEqual(got, part) {
		t.Fatalf("part round trip changed value: got=%#v want=%#v", got, part)
	}

	partialOutput, err := (PartFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(map[string]any{"type": spec.TextMessage, "content": "only"}),
	})
	if err != nil {
		t.Fatalf("convert partial object: %v", err)
	}
	partial := objects.ValueTo[spec.Part](partialOutput[partKey])
	if partial.Content != "only" || partial.ToolCall != (spec.ToolCall{}) || partial.Cache {
		t.Fatalf("unexpected partial part: %#v", partial)
	}
	partialObject, err := (ObjectFromPart{}).Perform(context.Background(), partialOutput)
	if err != nil {
		t.Fatalf("convert partial part: %v", err)
	}
	if _, exists := objects.ValueTo[map[string]any](partialObject[objectKey])["toolCall"]; exists {
		t.Fatal("empty toolCall was written onto the object")
	}
	fields, err := (FieldsFromPart{}).Perform(context.Background(), partialOutput)
	if err != nil {
		t.Fatalf("split partial part: %v", err)
	}
	if got := objects.ValueTo[spec.ToolCall](fields["toolCall"]); got != (spec.ToolCall{}) {
		t.Fatalf("fields dropped empty toolCall: %#v", got)
	}
}

func TestPartFieldsRoundTrip(t *testing.T) {
	input := map[string]*objects.Value{
		"type":           objects.NewValue(spec.TextMessage),
		"content":        objects.NewValue("task succeeded: task:1"),
		"class":          objects.NewValue(spec.ClassReasoning),
		"signature":      objects.NewValue("sig-1"),
		"status":         objects.NewValue(spec.StatusIncomplete),
		"cache":          objects.NewValue(true),
		"curContPatch":   objects.NewValue("c"),
		"curReasonPatch": objects.NewValue("r"),
		"toolCall": objects.NewValue(spec.ToolCall{
			Id: "call", Type: "function", Name: "lookup", Arguments: "{}", CurArgPatch: "p",
		}),
	}
	partOutput, err := (PartFromFields{}).Perform(context.Background(), input)
	if err != nil {
		t.Fatalf("build part from fields: %v", err)
	}
	part := objects.ValueTo[spec.Part](partOutput[partKey])
	fields, err := (FieldsFromPart{}).Perform(context.Background(), partOutput)
	if err != nil {
		t.Fatalf("split part: %v", err)
	}
	again, err := (PartFromFields{}).Perform(context.Background(), fields)
	if err != nil {
		t.Fatalf("rebuild part from fields: %v", err)
	}
	if got := objects.ValueTo[spec.Part](again[partKey]); !reflect.DeepEqual(got, part) || part.ToolCall.Name != "lookup" {
		t.Fatalf("field round trip changed value: got=%#v want=%#v", got, part)
	}
	if _, err := (PartFromFields{}).Perform(context.Background(), map[string]*objects.Value{
		"toolCall": objects.NewValue(map[string]any{"id": "call", "name": "lookup"}),
	}); err == nil || !strings.Contains(err.Error(), "spec.ToolCall") {
		t.Fatalf("object toolCall was accepted: %v", err)
	}

	missingCall, err := (PartFromFields{Type: spec.TextMessage}).Perform(context.Background(), map[string]*objects.Value{
		"content": objects.NewValue("task failed: task:1: boom"),
	})
	if err != nil {
		t.Fatalf("build part without toolCall: %v", err)
	}
	got := objects.ValueTo[spec.Part](missingCall[partKey])
	if got.Type != spec.TextMessage || got.Content != "task failed: task:1: boom" || got.ToolCall != (spec.ToolCall{}) {
		t.Fatalf("unexpected part without toolCall: %#v", got)
	}
}

func TestPartsFromObjectsRoundTrip(t *testing.T) {
	input := []map[string]any{
		{
			"type": spec.TextMessage, "content": "with call",
			"toolCall": map[string]any{"id": "call", "name": "lookup"},
		},
		{"type": spec.TextMessage, "content": "plain"},
	}
	partOutput, err := (PartsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert objects to parts: %v", err)
	}
	parts := objects.ValueTo[[]spec.Part](partOutput[partsKey])
	objectOutput, err := (ObjectsFromParts{}).Perform(context.Background(), partOutput)
	if err != nil {
		t.Fatalf("convert parts to objects: %v", err)
	}
	objectsOut := objects.ValueTo[[]map[string]any](objectOutput[objectsKey])
	if _, exists := objectsOut[0]["toolCall"]; !exists {
		t.Fatal("object dropped a toolCall")
	}
	if _, exists := objectsOut[1]["toolCall"]; exists {
		t.Fatal("object wrote an empty toolCall")
	}
	roundTrip, err := (PartsFromObjects{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip objects: %v", err)
	}
	if got := objects.ValueTo[[]spec.Part](roundTrip[partsKey]); !reflect.DeepEqual(got, parts) {
		t.Fatalf("parts round trip changed value: got=%#v want=%#v", got, parts)
	}
}

func TestPartsFromObjectsNamesInvalidItem(t *testing.T) {
	_, err := (PartsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue([]map[string]any{{"status": "nope"}}),
	})
	if err == nil || !strings.Contains(err.Error(), "object 0") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMessageFieldsUseParts(t *testing.T) {
	parts := []spec.Part{{
		Type:     spec.TextMessage,
		Content:  "done",
		ToolCall: spec.ToolCall{Id: "call", Name: "lookup"},
	}}
	messageOutput, err := (MessageFromFields{Role: spec.RoleTool}).Perform(context.Background(), map[string]*objects.Value{
		partsKey: objects.NewValue(parts),
	})
	if err != nil {
		t.Fatalf("build message from parts: %v", err)
	}
	fields, err := (FieldsFromMessage{}).Perform(context.Background(), messageOutput)
	if err != nil {
		t.Fatalf("split message: %v", err)
	}
	if got := objects.ValueTo[[]spec.Part](fields[partsKey]); !reflect.DeepEqual(got, parts) {
		t.Fatalf("message fields did not keep []spec.Part: %#v", got)
	}

	omitted, err := (MessageFromFields{Role: spec.RoleTool}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("build message without parts: %v", err)
	}
	message := objects.ValueTo[spec.Message](omitted[messageKey])
	if message.Role != spec.RoleTool || len(message.Parts) != 0 {
		t.Fatalf("omitted parts was not an empty slice: %#v", message)
	}
	emptyObjects, err := (ObjectsFromParts{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("convert omitted parts: %v", err)
	}
	if got := objects.ValueTo[[]map[string]any](emptyObjects[objectsKey]); len(got) != 0 {
		t.Fatalf("omitted parts was not an empty object slice: %#v", got)
	}
}

func TestToolCallObjectConversionRoundTrip(t *testing.T) {
	input := map[string]any{
		"id": "call", "type": "function", "name": "lookup", "arguments": "{}", "curArgPatch": "p",
	}
	callOutput, err := (ToolCallFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert object to toolCall: %v", err)
	}
	call := objects.ValueTo[spec.ToolCall](callOutput[toolCallKey])
	objectOutput, err := (ObjectFromToolCall{}).Perform(context.Background(), callOutput)
	if err != nil {
		t.Fatalf("convert toolCall to object: %v", err)
	}
	roundTrip, err := (ToolCallFromObject{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip object: %v", err)
	}
	if got := objects.ValueTo[spec.ToolCall](roundTrip[toolCallKey]); !reflect.DeepEqual(got, call) {
		t.Fatalf("toolCall round trip changed value: got=%#v want=%#v", got, call)
	}

	partialOutput, err := (ToolCallFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(map[string]any{"name": "lookup"}),
	})
	if err != nil {
		t.Fatalf("convert partial object: %v", err)
	}
	partial := objects.ValueTo[spec.ToolCall](partialOutput[toolCallKey])
	if partial.Name != "lookup" || partial.Id != "" || partial.Arguments != "" {
		t.Fatalf("unexpected partial toolCall: %#v", partial)
	}
	partialObjectOutput, err := (ObjectFromToolCall{}).Perform(context.Background(), partialOutput)
	if err != nil {
		t.Fatalf("convert partial toolCall: %v", err)
	}
	partialObject := objects.ValueTo[map[string]any](partialObjectOutput[objectKey])
	for _, key := range []string{"id", "type", "name", "arguments", "curArgPatch"} {
		if _, exists := partialObject[key]; !exists {
			t.Fatalf("object omitted %s", key)
		}
	}
}

func TestToolCallFieldsRoundTrip(t *testing.T) {
	callOutput, err := (ToolCallFromFields{Type: "function"}).Perform(context.Background(), map[string]*objects.Value{
		"id": objects.NewValue("call"), "name": objects.NewValue("lookup"),
	})
	if err != nil {
		t.Fatalf("build toolCall from fields: %v", err)
	}
	call := objects.ValueTo[spec.ToolCall](callOutput[toolCallKey])
	if call.Type != "function" || call.Arguments != "" || call.Name != "lookup" {
		t.Fatalf("unexpected toolCall: %#v", call)
	}
	fields, err := (FieldsFromToolCall{}).Perform(context.Background(), callOutput)
	if err != nil {
		t.Fatalf("split toolCall: %v", err)
	}
	if objects.ValueTo[string](fields["arguments"]) != "" || objects.ValueTo[string](fields["curArgPatch"]) != "" {
		t.Fatalf("fields dropped empty strings: %#v", fields)
	}
	again, err := (ToolCallFromFields{}).Perform(context.Background(), fields)
	if err != nil {
		t.Fatalf("rebuild toolCall: %v", err)
	}
	if got := objects.ValueTo[spec.ToolCall](again[toolCallKey]); !reflect.DeepEqual(got, call) {
		t.Fatalf("field round trip changed value: got=%#v want=%#v", got, call)
	}
}

func TestToolCallsFromObjectsRoundTrip(t *testing.T) {
	input := []map[string]any{
		{"id": "call", "name": "lookup"},
		{"name": "other", "arguments": "{}"},
	}
	callOutput, err := (ToolCallsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert objects to toolCalls: %v", err)
	}
	calls := objects.ValueTo[[]spec.ToolCall](callOutput[toolCallsKey])
	objectOutput, err := (ObjectsFromToolCalls{}).Perform(context.Background(), callOutput)
	if err != nil {
		t.Fatalf("convert toolCalls to objects: %v", err)
	}
	roundTrip, err := (ToolCallsFromObjects{}).Perform(context.Background(), objectOutput)
	if err != nil {
		t.Fatalf("convert round-trip objects: %v", err)
	}
	if got := objects.ValueTo[[]spec.ToolCall](roundTrip[toolCallsKey]); !reflect.DeepEqual(got, calls) {
		t.Fatalf("toolCalls round trip changed value: got=%#v want=%#v", got, calls)
	}
}

func TestToolCallsFromObjectsNamesInvalidItem(t *testing.T) {
	_, err := (ToolCallsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		objectsKey: objects.NewValue([]map[string]any{{"id": 1}}),
	})
	if err == nil || !strings.Contains(err.Error(), "object 0") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOmittedSpecDefaultsAreZero(t *testing.T) {
	messageFields, err := (FieldsFromMessage{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("split omitted message: %v", err)
	}
	if objects.ValueTo[string](messageFields["id"]) != "" || objects.ValueTo[string](messageFields["role"]) != "" || len(objects.ValueTo[[]spec.Part](messageFields[partsKey])) != 0 {
		t.Fatalf("omitted message was not zero: %#v", messageFields)
	}
	messageObject, err := (ObjectFromMessage{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("convert omitted message: %v", err)
	}
	gotMessage := objects.ValueTo[map[string]any](messageObject[objectKey])
	if gotMessage["id"] != "" || gotMessage["role"] != "" || len(gotMessage["parts"].([]any)) != 0 {
		t.Fatalf("omitted message object was not zero: %#v", gotMessage)
	}
	partFields, err := (FieldsFromPart{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("split omitted part: %v", err)
	}
	if objects.ValueTo[spec.ToolCall](partFields["toolCall"]) != (spec.ToolCall{}) {
		t.Fatalf("omitted part was not zero: %#v", partFields)
	}
	partObject, err := (ObjectFromPart{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("convert omitted part: %v", err)
	}
	if _, exists := objects.ValueTo[map[string]any](partObject[objectKey])["toolCall"]; exists {
		t.Fatal("zero part wrote toolCall")
	}
}

func TestPartFromObjectKeepsInProgressStatus(t *testing.T) {
	output, err := (PartFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		objectKey: objects.NewValue(map[string]any{"type": spec.TextMessage, "content": "hel", "status": spec.StatusInProgress}),
	})
	if err != nil {
		t.Fatalf("convert in-progress part: %v", err)
	}
	part := objects.ValueTo[spec.Part](output[partKey])
	if part.Status != spec.StatusInProgress {
		t.Fatalf("in-progress status was completed: %#v", part)
	}
}
