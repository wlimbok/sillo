package utils

import "testing"

func TestConvertByJSONConvertsCompatibleValues(t *testing.T) {
	target, err := ConvertByJSON[struct {
		Name  string `json:"name"`
		Count int    `json:"count"`
	}](map[string]any{"name": "test", "count": 3})
	if err != nil {
		t.Fatalf("convert by JSON: %v", err)
	}
	if target.Name != "test" || target.Count != 3 {
		t.Fatalf("unexpected target: %#v", target)
	}
}

func TestConvertByJSONReturnsMarshalError(t *testing.T) {
	if _, err := ConvertByJSON[struct{}](make(chan int)); err == nil {
		t.Fatal("expected marshal error")
	}
}

func TestConvertByJSONReturnsUnmarshalError(t *testing.T) {
	if _, err := ConvertByJSON[struct {
		Count int `json:"count"`
	}](map[string]any{"count": "invalid"}); err == nil {
		t.Fatal("expected unmarshal error")
	}
}
