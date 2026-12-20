package runtime

import (
	"context"
	"fmt"
	"strings"

	"github.com/wlimbok/sillo/builtin/validation"
	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

const (
	mailObjectKey  = "object"
	mailObjectsKey = "objects"
	mailKey        = "mail"
	mailsKey       = "mails"
)

// MailFromObject 把一个 JSON 对象转成 graph.Mail。
// MailFromObject converts one JSON object to graph.Mail.
//
// object 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// object are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 对象形状对不上邮件时失败。
// It fails when the object shape does not match a mail.
//
// 可配合 PostMail 使用。
// Can be used with PostMail.
type MailFromObject struct {
	Object any `json:"object,omitempty"`
}

func (node MailFromObject) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"object": objects.NewValue(node.Object),
	})
	value, err := validation.RequireInputType[map[string]any](input, mailObjectKey, "object")
	if err != nil {
		return nil, err
	}
	mail, err := mailFromObject(value)
	if err != nil {
		return nil, fmt.Errorf("convert object to graph.Mail: %w", err)
	}
	return map[string]*objects.Value{mailKey: objects.NewValue(mail)}, nil
}

// ObjectFromMail 把一封 graph.Mail 转成 JSON 对象。
// ObjectFromMail converts one graph.Mail to a JSON object.
//
// mail 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// mail are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 转换是结构展开，不会投递这封邮件。
// The conversion expands the structure. It does not post the mail.
type ObjectFromMail struct {
	Mail graph.Mail `json:"mail,omitempty"`
}

func (node ObjectFromMail) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"mail": objects.NewValue(node.Mail),
	})
	mail, err := validation.RequireInputType[graph.Mail](input, mailKey, "graph.Mail")
	if err != nil {
		return nil, err
	}
	return map[string]*objects.Value{mailObjectKey: objects.NewValue(objectFromMail(mail))}, nil
}

// MailsFromObjects 把 JSON 对象数组转成 graph.Mail 数组。
// MailsFromObjects converts an array of JSON objects to graph.Mail values.
//
// objects 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// objects are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 任何一项形状不对都会让整个节点失败。
// Any item with the wrong shape fails the whole node.
type MailsFromObjects struct {
	Objects any `json:"objects,omitempty"`
}

func (node MailsFromObjects) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"objects": objects.NewValue(node.Objects),
	})
	values, err := validation.RequireInputType[[]map[string]any](input, mailObjectsKey, "array<object>")
	if err != nil {
		return nil, err
	}
	mails := make([]graph.Mail, len(values))
	for index, value := range values {
		mail, err := mailFromObject(value)
		if err != nil {
			return nil, fmt.Errorf("convert object %d to graph.Mail: %w", index, err)
		}
		mails[index] = mail
	}
	return map[string]*objects.Value{mailsKey: objects.NewValue(mails)}, nil
}

// ObjectsFromMails 把 graph.Mail 数组转成 JSON 对象数组。
// ObjectsFromMails converts graph.Mail values to JSON objects.
//
// mails 是 config 默认值。输入没有这个字段时用字段值，Go 的 0、false、空字符串和 nil 都算已经给出；输入里出现这个字段就覆盖，显式零值也会覆盖非零默认值。类型检查和业务检查都针对合并后的值。
// mails are config defaults. An omitted input uses that field, and Go's 0, false, empty string, and nil all count as given. An input that contains the field overrides it, and an explicit zero overrides a non-zero default. Type checks and business checks use the merged value.
//
// 转换不改变邮件队列。
// The conversion does not change the mail queue.
type ObjectsFromMails struct {
	Mails []graph.Mail `json:"mails,omitempty"`
}

func (node ObjectsFromMails) Perform(_ context.Context, input map[string]*objects.Value) (map[string]*objects.Value, error) {
	input = validation.ApplyDefaults(input, map[string]*objects.Value{
		"mails": objects.NewValue(node.Mails),
	})
	mails, err := validation.RequireInputType[[]graph.Mail](input, mailsKey, "[]graph.Mail")
	if err != nil {
		return nil, err
	}
	values := make([]map[string]any, len(mails))
	for index, mail := range mails {
		values[index] = objectFromMail(mail)
	}
	return map[string]*objects.Value{mailObjectsKey: objects.NewValue(values)}, nil
}

func mailFromObject(value map[string]any) (graph.Mail, error) {
	object := validation.DereferenceValue(value)
	id, err := validation.StringField(object, "id")
	if err != nil {
		return graph.Mail{}, err
	}
	mailType, err := validation.StringField(object, "type")
	if err != nil {
		return graph.Mail{}, err
	}
	if strings.TrimSpace(mailType) == "" {
		return graph.Mail{}, fmt.Errorf("field type is required")
	}
	body := map[string]*objects.Value{}
	if rawBody, exists := validation.MapField(object, "body"); exists && rawBody != nil {
		body, err = valueMapFromAny(rawBody)
		if err != nil {
			return graph.Mail{}, fmt.Errorf("field body must be object: %w", err)
		}
	}
	return graph.Mail{Id: id, Type: mailType, Body: body}, nil
}

func objectFromMail(mail graph.Mail) map[string]any {
	body := make(map[string]any, len(mail.Body))
	for key, value := range mail.Body {
		body[key] = objects.ValueTo[any](value)
	}
	object := map[string]any{
		"type": mail.Type,
		"body": body,
	}
	if mail.Id != "" {
		object["id"] = mail.Id
	}
	return object
}
