package jsonschema

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnyOfMarshalsNestedKindsAsValues(t *testing.T) {
	b, err := json.Marshal(AnyOf(String("s"), Integer("i")).Value())
	if err != nil {
		t.Fatalf("marshal anyOf: %v", err)
	}
	got := string(b)
	if !strings.Contains(got, `"anyOf":[{"description":"s","type":"string"},{"description":"i","type":"integer"}]`) {
		t.Fatalf("unexpected anyOf json: %s", got)
	}
}

func TestEnumIgnoresNilKinds(t *testing.T) {
	b, err := json.Marshal(Enum("d", nil, String("s")).Value())
	if err != nil {
		t.Fatalf("marshal enum: %v", err)
	}
	got := string(b)
	if !strings.Contains(got, `"description":"d"`) || !strings.Contains(got, `"type":["string"]`) {
		t.Fatalf("unexpected enum json: %s", got)
	}
}

func TestAnyOfIgnoresTypedNilKind(t *testing.T) {
	var s *StringKind
	b, err := json.Marshal(AnyOf(s, Integer("i")).Value())
	if err != nil {
		t.Fatalf("marshal anyOf: %v", err)
	}
	got := string(b)
	if !strings.Contains(got, `"anyOf":[{"description":"i","type":"integer"}]`) {
		t.Fatalf("unexpected anyOf json: %s", got)
	}
}

func TestEnumIgnoresTypedNilKind(t *testing.T) {
	var s *StringKind
	b, err := json.Marshal(Enum("d", s, Integer("i")).Value())
	if err != nil {
		t.Fatalf("marshal enum: %v", err)
	}
	got := string(b)
	if !strings.Contains(got, `"description":"d"`) || !strings.Contains(got, `"type":["integer"]`) {
		t.Fatalf("unexpected enum json: %s", got)
	}
}

func TestValueKindRecognizesAnyOfAfterJSONRoundTrip(t *testing.T) {
	origin := AnyOf(String("s"), Integer("i")).Value()
	b, err := json.Marshal(origin)
	if err != nil {
		t.Fatalf("marshal anyOf: %v", err)
	}

	var decoded Value
	if err = json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("unmarshal anyOf: %v", err)
	}

	if _, ok := decoded.Kind().(AnyOfKind); !ok {
		t.Fatalf("expected AnyOfKind after round trip, got: %T", decoded.Kind())
	}
}

func TestValueKindRecognizesEnumAfterJSONRoundTrip(t *testing.T) {
	origin := Enum("d", String("s"), Integer("i")).Value()
	b, err := json.Marshal(origin)
	if err != nil {
		t.Fatalf("marshal enum: %v", err)
	}

	var decoded Value
	if err = json.Unmarshal(b, &decoded); err != nil {
		t.Fatalf("unmarshal enum: %v", err)
	}

	if _, ok := decoded.Kind().(EnumKind); !ok {
		t.Fatalf("expected EnumKind after round trip, got: %T", decoded.Kind())
	}
}
