package runtime

import (
	"context"
	"reflect"
	"testing"

	"github.com/wlimbok/sillo/graph"
	"github.com/wlimbok/sillo/internal/objects"
)

func TestMailObjectConversionRoundTrip(t *testing.T) {
	input := map[string]any{
		"id":   "mail-1",
		"type": "message",
		"body": map[string]any{"value": "hello", "count": 2},
	}
	mailOutput, err := (MailFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		mailObjectKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert object to mail: %v", err)
	}
	mail := objects.ValueTo[graph.Mail](mailOutput[mailKey])
	if mail.Id != "mail-1" || mail.Type != "message" || objects.ValueTo[string](mail.Body["value"]) != "hello" || objects.ValueTo[int](mail.Body["count"]) != 2 {
		t.Fatalf("unexpected mail: %#v", mail)
	}
	objectOutput, err := (ObjectFromMail{}).Perform(context.Background(), mailOutput)
	if err != nil {
		t.Fatalf("convert mail to object: %v", err)
	}
	roundTrip := objects.ValueTo[map[string]any](objectOutput[mailObjectKey])
	if !reflect.DeepEqual(roundTrip, input) {
		t.Fatalf("mail round trip changed object: got=%#v want=%#v", roundTrip, input)
	}
}

func TestMailObjectArrayConversionRoundTrip(t *testing.T) {
	input := []map[string]any{{
		"id":   "mail-2",
		"type": "message",
		"body": map[string]any{"value": "hello"},
	}}
	mailOutput, err := (MailsFromObjects{}).Perform(context.Background(), map[string]*objects.Value{
		mailObjectsKey: objects.NewValue(input),
	})
	if err != nil {
		t.Fatalf("convert objects to mails: %v", err)
	}
	mails := objects.ValueTo[[]graph.Mail](mailOutput[mailsKey])
	if len(mails) != 1 || mails[0].Id != "mail-2" || mails[0].Type != "message" || objects.ValueTo[string](mails[0].Body["value"]) != "hello" {
		t.Fatalf("unexpected mails: %#v", mails)
	}
	objectOutput, err := (ObjectsFromMails{}).Perform(context.Background(), mailOutput)
	if err != nil {
		t.Fatalf("convert mails to objects: %v", err)
	}
	roundTrip := objects.ValueTo[[]map[string]any](objectOutput[mailObjectsKey])
	if !reflect.DeepEqual(roundTrip, input) {
		t.Fatalf("mails round trip changed objects: got=%#v want=%#v", roundTrip, input)
	}
}

func TestOmittedMailDefaultsAreZero(t *testing.T) {
	objectOutput, err := (ObjectFromMail{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("omitted mail: %v", err)
	}
	object := objects.ValueTo[map[string]any](objectOutput[mailObjectKey])
	if _, exists := object["id"]; exists || object["type"] != "" || len(object["body"].(map[string]any)) != 0 {
		t.Fatalf("omitted mail object: %#v", object)
	}
	objectsOutput, err := (ObjectsFromMails{}).Perform(context.Background(), nil)
	if err != nil {
		t.Fatalf("omitted mails: %v", err)
	}
	if got := objects.ValueTo[[]map[string]any](objectsOutput[mailObjectsKey]); len(got) != 0 {
		t.Fatalf("omitted mails objects: %#v", got)
	}
}

func TestMailFromObjectRejectsInvalidType(t *testing.T) {
	if _, err := (MailFromObject{}).Perform(context.Background(), map[string]*objects.Value{
		mailObjectKey: objects.NewValue(map[string]any{"body": map[string]any{}}),
	}); err == nil {
		t.Fatal("mail without type accepted")
	}
}
