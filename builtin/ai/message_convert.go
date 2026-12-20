package ai

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/wlimbok/sillo/ai/spec"
	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/internal/jsonschema"
	"github.com/wlimbok/sillo/internal/objects"
)

const (
	objectKey    = "object"
	objectsKey   = "objects"
	messageKey   = "message"
	messagesKey  = "messages"
	partKey      = "part"
	partsKey     = "parts"
	toolCallKey  = "toolCall"
	toolCallsKey = "toolCalls"
)

// ToolDefFromObject 把一个 JSON 对象转成一条 toolDef。
// ToolDefFromObject converts one JSON object into one toolDef.
//
// object 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// object are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type ToolDefFromObject struct {
	Object any `json:"object,omitempty"`
}

func (node ToolDefFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(node.Object),
	})
	value, err := validation.RequireInputType[map[string]any](input, objectKey, "object")
	if err != nil {
		return nil, err
	}
	definition, err := toolDefFromObject(value)
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{"toolDef": objects.NewValue(definition)}, nil
}

// ToolDefsFromObjects 把 JSON 对象数组转成 toolDef 数组。
// ToolDefsFromObjects converts an array of JSON objects into toolDef values.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type ToolDefsFromObjects struct {
	Objects any `json:"objects,omitempty"`
}

func (node ToolDefsFromObjects) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"objects": objects.NewValue(node.Objects),
	})
	values, err := validation.RequireInputType[[]map[string]any](input, objectsKey, "array<object>")
	if err != nil {
		return nil, err
	}
	definitions := make([]spec.ToolDef, len(values))
	for index, value := range values {
		definition, err := toolDefFromObject(value)
		if err != nil {
			return nil, fmt.Errorf("convert object %d to ai.ToolDef: %w", index, err)
		}
		definitions[index] = definition
	}
	return map[string]*objects.Value{"toolDefs": objects.NewValue(definitions)}, nil
}

func toolDefFromObject(value map[string]any) (spec.ToolDef, error) {
	object := validation.DereferenceValue(value)
	name, err := validation.StringField(object, "name")
	if err != nil {
		return spec.ToolDef{}, err
	}
	if strings.TrimSpace(name) == "" {
		return spec.ToolDef{}, fmt.Errorf("field name is required")
	}
	description, exists := validation.MapField(object, "description")
	if !exists {
		return spec.ToolDef{}, fmt.Errorf("field description is required")
	}
	descriptionText, ok := validation.StringValue(description)
	if !ok {
		return spec.ToolDef{}, fmt.Errorf("field description must be string")
	}
	rawSchema, exists := validation.MapField(object, "inputSchema")
	if !exists {
		return spec.ToolDef{}, fmt.Errorf("field inputSchema is required")
	}
	var inputSchema jsonschema.Value
	switch schema := rawSchema.(type) {
	case jsonschema.Value:
		inputSchema = schema
	case map[string]any:
		inputSchema = jsonschema.Value(schema)
	default:
		return spec.ToolDef{}, fmt.Errorf("field inputSchema must be object")
	}
	cache, err := validation.BoolField(object, "cache")
	if err != nil {
		return spec.ToolDef{}, err
	}
	return spec.ToolDef{
		Name:        name,
		Description: descriptionText,
		InputSchema: inputSchema,
		Cache:       cache,
	}, nil
}

// MessageFromObject 把一个 JSON 对象转成一条 AI 消息。
// MessageFromObject converts one JSON object into one AI message.
//
// object 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// object are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type MessageFromObject struct {
	Object any `json:"object,omitempty"`
}

func (node MessageFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(node.Object),
	})
	value, err := validation.RequireInputType[map[string]any](input, objectKey, "object")
	if err != nil {
		return nil, err
	}
	message, err := messageFromObject(value)
	if err != nil {
		return nil, fmt.Errorf("convert object to ai.Message: %w", err)
	}
	return map[string]*objects.Value{messageKey: objects.NewValue(message)}, nil
}

// FieldsFromMessage 把一条消息拆成 id、role 和 parts。
// FieldsFromMessage splits one message into id, role, and parts.
//
// message 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// message is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// parts 输出是 []spec.Part。可配合 MessageFromFields 使用。
// The parts output is []spec.Part. Can be used with MessageFromFields.
type FieldsFromMessage struct {
	Message spec.Message `json:"message,omitempty"`
}

func (node FieldsFromMessage) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"message": objects.NewValue(node.Message),
	})
	message, err := validation.RequireInputType[spec.Message](input, messageKey, "spec.Message")
	if err != nil {
		return nil, fmt.Errorf("FieldsFromMessage err: %w", err)
	}
	return map[string]*objects.Value{
		"id":     objects.NewValue(message.Id),
		"role":   objects.NewValue(message.Role),
		partsKey: objects.NewValue(message.Parts),
	}, nil
}

// MessageFromFields 用 id、role 和 parts 组成一条消息。
// MessageFromFields builds one message from id, role, and parts.
//
// id、role 和 parts 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// id, role, and parts are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// id 可以是空字符串。role 不能为空白。parts 是 []spec.Part，按给定顺序保留。
// id may be empty. role cannot be blank. parts are []spec.Part and stay in the given order.
type MessageFromFields struct {
	Id    string      `json:"id,omitempty"`
	Role  string      `json:"role,omitempty"`
	Parts []spec.Part `json:"parts,omitempty"`
}

func (node MessageFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"id":     objects.NewValue(node.Id),
		"role":   objects.NewValue(node.Role),
		partsKey: objects.NewValue(node.Parts),
	})
	id, err := validation.RequireInputType[string](input, "id", "string")
	if err != nil {
		return nil, fmt.Errorf("MessageFromFields err: %w", err)
	}
	role, err := validation.RequireNonBlankStringInput(input, "role")
	if err != nil {
		return nil, fmt.Errorf("MessageFromFields err: %w", err)
	}
	parts, err := validation.RequireInputType[[]spec.Part](input, partsKey, "[]spec.Part")
	if err != nil {
		return nil, fmt.Errorf("MessageFromFields err: %w", err)
	}
	return map[string]*objects.Value{messageKey: objects.NewValue(spec.Message{
		Id:    id,
		Role:  role,
		Parts: parts,
	})}, nil
}

// ObjectFromMessage 把一条 AI 消息转成 JSON 对象。
// ObjectFromMessage converts one AI message into a JSON object.
//
// message 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// message are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type ObjectFromMessage struct {
	Message spec.Message `json:"message,omitempty"`
}

func (node ObjectFromMessage) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"message": objects.NewValue(node.Message),
	})
	message, err := validation.RequireInputType[spec.Message](input, messageKey, "spec.Message")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{objectKey: objects.NewValue(objectFromMessage(message))}, nil
}

// MessagesFromObjects 把 JSON 对象数组转成 AI 消息数组。
// MessagesFromObjects converts JSON objects into AI messages.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type MessagesFromObjects struct {
	Objects any `json:"objects,omitempty"`
}

func (node MessagesFromObjects) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"objects": objects.NewValue(node.Objects),
	})
	values, err := validation.RequireInputType[[]map[string]any](input, objectsKey, "array<object>")
	if err != nil {
		return nil, err
	}
	messages := make([]spec.Message, len(values))
	for index, value := range values {
		message, err := messageFromObject(value)
		if err != nil {
			return nil, fmt.Errorf("convert object %d to ai.Message: %w", index, err)
		}
		messages[index] = message
	}
	return map[string]*objects.Value{messagesKey: objects.NewValue(messages)}, nil
}

// ObjectsFromMessages 把 AI 消息数组转成 JSON 对象数组。
// ObjectsFromMessages converts AI messages into JSON objects.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 形状对不上目标类型时失败。
// A shape that does not match the target type fails.
type ObjectsFromMessages struct {
	Messages []spec.Message `json:"messages,omitempty"`
}

func (node ObjectsFromMessages) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"messages": objects.NewValue(node.Messages),
	})
	messages, err := validation.RequireInputType[[]spec.Message](input, messagesKey, "[]spec.Message")
	if err != nil {
		return nil, err
	}
	values := make([]map[string]any, len(messages))
	for index, message := range messages {
		values[index] = objectFromMessage(message)
	}
	return map[string]*objects.Value{objectsKey: objects.NewValue(values)}, nil
}

// PartFromObject 把一个 JSON 对象转成一段。
// PartFromObject converts one JSON object into one part.
//
// object 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// object is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 缺的字段是零值。toolCall 只有对象里有这个字段时才读。
// A missing field is zero. toolCall is read only when the object has that field.
type PartFromObject struct {
	Object any `json:"object,omitempty"`
}

func (node PartFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		objectKey: objects.NewValue(node.Object),
	})
	value, err := validation.RequireInputType[map[string]any](input, objectKey, "object")
	if err != nil {
		return nil, err
	}
	part, err := partFromObject(validation.DereferenceValue(value))
	if err != nil {
		return nil, fmt.Errorf("convert object to ai.Part: %w", err)
	}
	return map[string]*objects.Value{partKey: objects.NewValue(part)}, nil
}

// PartsFromObjects 把 JSON 对象数组转成段数组。输入就是这个数组，不是消息上的 parts 字段。
// PartsFromObjects converts a JSON object array into parts. The input is that array, not a message's parts field.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 某一项转失败时，错误带上它的下标。
// A failed item names its index.
type PartsFromObjects struct {
	Objects any `json:"objects,omitempty"`
}

func (node PartsFromObjects) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		objectsKey: objects.NewValue(node.Objects),
	})
	values, err := validation.RequireInputType[[]map[string]any](input, objectsKey, "array<object>")
	if err != nil {
		return nil, err
	}
	parts := make([]spec.Part, len(values))
	for index, value := range values {
		part, err := partFromObject(validation.DereferenceValue(value))
		if err != nil {
			return nil, fmt.Errorf("convert object %d to ai.Part: %w", index, err)
		}
		parts[index] = part
	}
	return map[string]*objects.Value{partsKey: objects.NewValue(parts)}, nil
}

// ObjectFromPart 把一段转成 JSON 对象。空的 toolCall 不写入对象。
// ObjectFromPart converts one part into a JSON object. An empty toolCall is left out.
//
// part 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// part is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type ObjectFromPart struct {
	Part spec.Part `json:"part,omitempty"`
}

func (node ObjectFromPart) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		partKey: objects.NewValue(node.Part),
	})
	part, err := validation.RequireInputType[spec.Part](input, partKey, "spec.Part")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{objectKey: objects.NewValue(objectFromPart(part))}, nil
}

// ObjectsFromParts 把段数组转成 JSON 对象数组。每一项的空 toolCall 都不写入。
// ObjectsFromParts converts parts into JSON objects. An empty toolCall is left out of each item.
//
// parts 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// parts is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type ObjectsFromParts struct {
	Parts []spec.Part `json:"parts,omitempty"`
}

func (node ObjectsFromParts) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		partsKey: objects.NewValue(node.Parts),
	})
	parts, err := validation.RequireInputType[[]spec.Part](input, partsKey, "[]spec.Part")
	if err != nil {
		return nil, err
	}
	values := make([]map[string]any, len(parts))
	for index, part := range parts {
		values[index] = objectFromPart(part)
	}
	return map[string]*objects.Value{objectsKey: objects.NewValue(values)}, nil
}

// PartFromFields 用 type、content、class、signature、status、cache、curContPatch、curReasonPatch 和 toolCall 组成一段。
// PartFromFields builds one part from type, content, class, signature, status, cache, curContPatch, curReasonPatch, and toolCall.
//
// 这些字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// These fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// toolCall 是 spec.ToolCall。没连上时用节点上的值，零值是空调用。对象先用 ToolCallFromObject 转成 spec.ToolCall。
// toolCall is a spec.ToolCall. An omitted input uses the value on the node, and the zero value is an empty call. An object is converted with ToolCallFromObject first.
type PartFromFields struct {
	Type           string        `json:"type,omitempty"`
	Content        string        `json:"content,omitempty"`
	Class          string        `json:"class,omitempty"`
	Signature      string        `json:"signature,omitempty"`
	Status         int           `json:"status,omitempty"`
	Cache          bool          `json:"cache,omitempty"`
	CurContPatch   string        `json:"curContPatch,omitempty"`
	CurReasonPatch string        `json:"curReasonPatch,omitempty"`
	ToolCall       spec.ToolCall `json:"toolCall,omitempty"`
}

func (node PartFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"type":           objects.NewValue(node.Type),
		"content":        objects.NewValue(node.Content),
		"class":          objects.NewValue(node.Class),
		"signature":      objects.NewValue(node.Signature),
		"status":         objects.NewValue(node.Status),
		"cache":          objects.NewValue(node.Cache),
		"curContPatch":   objects.NewValue(node.CurContPatch),
		"curReasonPatch": objects.NewValue(node.CurReasonPatch),
		"toolCall":       objects.NewValue(node.ToolCall),
	})
	partType, err := validation.RequireInputType[string](input, "type", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	content, err := validation.RequireInputType[string](input, "content", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	class, err := validation.RequireInputType[string](input, "class", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	signature, err := validation.RequireInputType[string](input, "signature", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	status, err := validation.RequireInputType[int](input, "status", "int")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	cache, err := validation.RequireInputType[bool](input, "cache", "bool")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	curContPatch, err := validation.RequireInputType[string](input, "curContPatch", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	curReasonPatch, err := validation.RequireInputType[string](input, "curReasonPatch", "string")
	if err != nil {
		return nil, fmt.Errorf("PartFromFields err: %w", err)
	}
	rawToolCall := objects.ValueTo[any](input["toolCall"])
	toolCall, ok := rawToolCall.(spec.ToolCall)
	if !ok {
		return nil, fmt.Errorf("PartFromFields err: input \"toolCall\" must be of type spec.ToolCall")
	}
	return map[string]*objects.Value{partKey: objects.NewValue(spec.Part{
		Type:           partType,
		Content:        content,
		Class:          class,
		Signature:      signature,
		ToolCall:       toolCall,
		Status:         status,
		Cache:          cache,
		CurContPatch:   curContPatch,
		CurReasonPatch: curReasonPatch,
	})}, nil
}

// FieldsFromPart 把一段拆成 type、content、class、signature、status、cache、curContPatch、curReasonPatch 和 toolCall。
// FieldsFromPart splits one part into type, content, class, signature, status, cache, curContPatch, curReasonPatch, and toolCall.
//
// part 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// part is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// toolCall 始终输出 spec.ToolCall，空调用也输出。可配合 PartFromFields 使用。
// toolCall is always a spec.ToolCall, including an empty call. Can be used with PartFromFields.
type FieldsFromPart struct {
	Part spec.Part `json:"part,omitempty"`
}

func (node FieldsFromPart) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		partKey: objects.NewValue(node.Part),
	})
	part, err := validation.RequireInputType[spec.Part](input, partKey, "spec.Part")
	if err != nil {
		return nil, fmt.Errorf("FieldsFromPart err: %w", err)
	}
	return map[string]*objects.Value{
		"type":           objects.NewValue(part.Type),
		"content":        objects.NewValue(part.Content),
		"class":          objects.NewValue(part.Class),
		"signature":      objects.NewValue(part.Signature),
		"status":         objects.NewValue(part.Status),
		"cache":          objects.NewValue(part.Cache),
		"curContPatch":   objects.NewValue(part.CurContPatch),
		"curReasonPatch": objects.NewValue(part.CurReasonPatch),
		"toolCall":       objects.NewValue(part.ToolCall),
	}, nil
}

// ToolCallFromObject 把一个 JSON 对象转成一个 spec.ToolCall。
// ToolCallFromObject converts one JSON object into one spec.ToolCall.
//
// object 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// object is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 缺的字段是零值。
// A missing field is zero.
type ToolCallFromObject struct {
	Object any `json:"object,omitempty"`
}

func (node ToolCallFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		objectKey: objects.NewValue(node.Object),
	})
	value, err := validation.RequireInputType[map[string]any](input, objectKey, "object")
	if err != nil {
		return nil, err
	}
	toolCall, err := toolCallFromObject(value)
	if err != nil {
		return nil, fmt.Errorf("convert object to ai.ToolCall: %w", err)
	}
	return map[string]*objects.Value{toolCallKey: objects.NewValue(toolCall)}, nil
}

// ToolCallsFromObjects 把 JSON 对象数组转成 spec.ToolCall 数组。输入就是这个数组。
// ToolCallsFromObjects converts a JSON object array into spec.ToolCall values. The input is that array.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 某一项转失败时，错误带上它的下标。
// A failed item names its index.
type ToolCallsFromObjects struct {
	Objects any `json:"objects,omitempty"`
}

func (node ToolCallsFromObjects) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		objectsKey: objects.NewValue(node.Objects),
	})
	values, err := validation.RequireInputType[[]map[string]any](input, objectsKey, "array<object>")
	if err != nil {
		return nil, err
	}
	toolCalls := make([]spec.ToolCall, len(values))
	for index, value := range values {
		toolCall, err := toolCallFromObject(value)
		if err != nil {
			return nil, fmt.Errorf("convert object %d to ai.ToolCall: %w", index, err)
		}
		toolCalls[index] = toolCall
	}
	return map[string]*objects.Value{toolCallsKey: objects.NewValue(toolCalls)}, nil
}

// ObjectFromToolCall 把一个 spec.ToolCall 转成 JSON 对象。id、type、name、arguments、curArgPatch 都写入，空字符串也写入。
// ObjectFromToolCall converts one spec.ToolCall into a JSON object. id, type, name, arguments, and curArgPatch are all written, including empty strings.
//
// toolCall 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// toolCall is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type ObjectFromToolCall struct {
	ToolCall spec.ToolCall `json:"toolCall,omitempty"`
}

func (node ObjectFromToolCall) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		toolCallKey: objects.NewValue(node.ToolCall),
	})
	toolCall, err := validation.RequireInputType[spec.ToolCall](input, toolCallKey, "spec.ToolCall")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{objectKey: objects.NewValue(objectFromToolCall(toolCall))}, nil
}

// ObjectsFromToolCalls 把 spec.ToolCall 数组转成 JSON 对象数组。每一项都写入全部字段。
// ObjectsFromToolCalls converts spec.ToolCall values into JSON objects. Each item writes every field.
//
// toolCalls 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// toolCalls is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
type ObjectsFromToolCalls struct {
	ToolCalls []spec.ToolCall `json:"toolCalls,omitempty"`
}

func (node ObjectsFromToolCalls) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		toolCallsKey: objects.NewValue(node.ToolCalls),
	})
	toolCalls, err := validation.RequireInputType[[]spec.ToolCall](input, toolCallsKey, "[]spec.ToolCall")
	if err != nil {
		return nil, err
	}
	values := make([]map[string]any, len(toolCalls))
	for index, toolCall := range toolCalls {
		values[index] = objectFromToolCall(toolCall)
	}
	return map[string]*objects.Value{objectsKey: objects.NewValue(values)}, nil
}

// ToolCallFromFields 用 id、type、name、arguments 和 curArgPatch 组成一个 spec.ToolCall。
// ToolCallFromFields builds one spec.ToolCall from id, type, name, arguments, and curArgPatch.
//
// 这些字段是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// These fields are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 缺的字段是空字符串。
// A missing field is an empty string.
type ToolCallFromFields struct {
	Id          string `json:"id,omitempty"`
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
	CurArgPatch string `json:"curArgPatch,omitempty"`
}

func (node ToolCallFromFields) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"id":          objects.NewValue(node.Id),
		"type":        objects.NewValue(node.Type),
		"name":        objects.NewValue(node.Name),
		"arguments":   objects.NewValue(node.Arguments),
		"curArgPatch": objects.NewValue(node.CurArgPatch),
	})
	id, err := validation.RequireInputType[string](input, "id", "string")
	if err != nil {
		return nil, fmt.Errorf("ToolCallFromFields err: %w", err)
	}
	callType, err := validation.RequireInputType[string](input, "type", "string")
	if err != nil {
		return nil, fmt.Errorf("ToolCallFromFields err: %w", err)
	}
	name, err := validation.RequireInputType[string](input, "name", "string")
	if err != nil {
		return nil, fmt.Errorf("ToolCallFromFields err: %w", err)
	}
	arguments, err := validation.RequireInputType[string](input, "arguments", "string")
	if err != nil {
		return nil, fmt.Errorf("ToolCallFromFields err: %w", err)
	}
	curArgPatch, err := validation.RequireInputType[string](input, "curArgPatch", "string")
	if err != nil {
		return nil, fmt.Errorf("ToolCallFromFields err: %w", err)
	}
	return map[string]*objects.Value{toolCallKey: objects.NewValue(spec.ToolCall{
		Id:          id,
		Type:        callType,
		Name:        name,
		Arguments:   arguments,
		CurArgPatch: curArgPatch,
	})}, nil
}

// FieldsFromToolCall 把一个 spec.ToolCall 拆成 id、type、name、arguments 和 curArgPatch。
// FieldsFromToolCall splits one spec.ToolCall into id, type, name, arguments, and curArgPatch.
//
// toolCall 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// toolCall is a config default. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 五个字段都输出，空字符串也输出。可配合 ToolCallFromFields 使用。
// All five fields are present, including empty strings. Can be used with ToolCallFromFields.
type FieldsFromToolCall struct {
	ToolCall spec.ToolCall `json:"toolCall,omitempty"`
}

func (node FieldsFromToolCall) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		toolCallKey: objects.NewValue(node.ToolCall),
	})
	toolCall, err := validation.RequireInputType[spec.ToolCall](input, toolCallKey, "spec.ToolCall")
	if err != nil {
		return nil, fmt.Errorf("FieldsFromToolCall err: %w", err)
	}
	return map[string]*objects.Value{
		"id":          objects.NewValue(toolCall.Id),
		"type":        objects.NewValue(toolCall.Type),
		"name":        objects.NewValue(toolCall.Name),
		"arguments":   objects.NewValue(toolCall.Arguments),
		"curArgPatch": objects.NewValue(toolCall.CurArgPatch),
	}, nil
}

func messageFromObject(value map[string]any) (spec.Message, error) {
	object := validation.DereferenceValue(value)
	var message spec.Message
	var err error
	if message.Id, err = validation.StringField(object, "id"); err != nil {
		return spec.Message{}, err
	}
	if message.Role, err = validation.StringField(object, "role"); err != nil {
		return spec.Message{}, err
	}
	message.Parts, err = partsFromObject(object)
	if err != nil {
		return spec.Message{}, err
	}
	return message, nil
}

func partsFromObject(object reflect.Value) ([]spec.Part, error) {
	value, exists := validation.MapField(object, "parts")
	if !exists {
		return nil, nil
	}
	items := validation.DereferenceValue(value)
	if !items.IsValid() || (items.Kind() != reflect.Slice && items.Kind() != reflect.Array) {
		return nil, fmt.Errorf("field parts must be array")
	}
	parts := make([]spec.Part, 0, items.Len())
	for index := 0; index < items.Len(); index++ {
		item := items.Index(index).Interface()
		partObject := validation.DereferenceValue(item)
		if !validation.IsObjectValue(partObject) {
			return nil, fmt.Errorf("field parts[%d] must be object", index)
		}
		part, err := partFromObject(partObject)
		if err != nil {
			return nil, fmt.Errorf("field parts[%d]: %w", index, err)
		}
		parts = append(parts, part)
	}
	return parts, nil
}

func partFromObject(object reflect.Value) (spec.Part, error) {
	var part spec.Part
	var err error
	if part.Type, err = validation.StringField(object, "type"); err != nil {
		return spec.Part{}, err
	}
	if part.Content, err = validation.StringField(object, "content"); err != nil {
		return spec.Part{}, err
	}
	if part.Class, err = validation.StringField(object, "class"); err != nil {
		return spec.Part{}, err
	}
	if part.Signature, err = validation.StringField(object, "signature"); err != nil {
		return spec.Part{}, err
	}
	if part.Status, err = validation.IntField(object, "status"); err != nil {
		return spec.Part{}, err
	}
	if part.Cache, err = validation.BoolField(object, "cache"); err != nil {
		return spec.Part{}, err
	}
	if part.CurContPatch, err = validation.StringField(object, "curContPatch"); err != nil {
		return spec.Part{}, err
	}
	if part.CurReasonPatch, err = validation.StringField(object, "curReasonPatch"); err != nil {
		return spec.Part{}, err
	}
	if toolCall, exists := validation.MapField(object, "toolCall"); exists {
		part.ToolCall, err = toolCallFromObject(toolCall)
		if err != nil {
			return spec.Part{}, fmt.Errorf("field toolCall: %w", err)
		}
	}
	return part, nil
}

func toolCallFromObject(value any) (spec.ToolCall, error) {
	object := validation.DereferenceValue(value)
	if !validation.IsObjectValue(object) {
		return spec.ToolCall{}, fmt.Errorf("must be object")
	}
	var toolCall spec.ToolCall
	var err error
	if toolCall.Id, err = validation.StringField(object, "id"); err != nil {
		return spec.ToolCall{}, err
	}
	if toolCall.Type, err = validation.StringField(object, "type"); err != nil {
		return spec.ToolCall{}, err
	}
	if toolCall.Name, err = validation.StringField(object, "name"); err != nil {
		return spec.ToolCall{}, err
	}
	if toolCall.Arguments, err = validation.StringField(object, "arguments"); err != nil {
		return spec.ToolCall{}, err
	}
	if toolCall.CurArgPatch, err = validation.StringField(object, "curArgPatch"); err != nil {
		return spec.ToolCall{}, err
	}
	return toolCall, nil
}

func objectFromMessage(message spec.Message) map[string]any {
	parts := make([]any, 0, len(message.Parts))
	for _, part := range message.Parts {
		parts = append(parts, objectFromPart(part))
	}
	return map[string]any{
		"id":    message.Id,
		"role":  message.Role,
		"parts": parts,
	}
}

func objectFromPart(part spec.Part) map[string]any {
	value := map[string]any{
		"type":           part.Type,
		"content":        part.Content,
		"class":          part.Class,
		"signature":      part.Signature,
		"status":         part.Status,
		"cache":          part.Cache,
		"curContPatch":   part.CurContPatch,
		"curReasonPatch": part.CurReasonPatch,
	}
	if part.ToolCall != (spec.ToolCall{}) {
		value["toolCall"] = objectFromToolCall(part.ToolCall)
	}
	return value
}

func objectFromToolCall(toolCall spec.ToolCall) map[string]any {
	return map[string]any{
		"id":          toolCall.Id,
		"type":        toolCall.Type,
		"name":        toolCall.Name,
		"arguments":   toolCall.Arguments,
		"curArgPatch": toolCall.CurArgPatch,
	}
}
