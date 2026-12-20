package objects

import (
	"encoding/json"
	"reflect"
	"testing"
)

type valueWithPrivateData struct {
	Name   string
	hidden map[string][]int
}

type mutatingJSONValue struct {
	Count int
}

func (v *mutatingJSONValue) MarshalJSON() ([]byte, error) {
	v.Count++
	return []byte(`{"count":1}`), nil
}

func TestValueToNilValueReturnsZeroValue(t *testing.T) {
	got := ValueTo[string](nil)
	if got != "" {
		t.Fatalf("expected zero value, got: %q", got)
	}
}

func TestRequireValueConvertsJSONValue(t *testing.T) {
	got, err := RequireValue[map[string]any](NewValue(map[string]int{"count": 2}))
	if err != nil {
		t.Fatalf("require value: %v", err)
	}
	if !reflect.DeepEqual(got, map[string]any{"count": float64(2)}) {
		t.Fatalf("unexpected converted value: %#v", got)
	}
}

func TestRequireValuePreservesConcreteType(t *testing.T) {
	got, err := RequireValue[*mutatingJSONValue](NewValue(&mutatingJSONValue{Count: 2}))
	if err != nil {
		t.Fatalf("require concrete value: %v", err)
	}
	if got.Count != 2 {
		t.Fatalf("unexpected concrete value: %#v", got)
	}
}

func TestRequireValueRejectsInvalidValues(t *testing.T) {
	for name, value := range map[string]*Value{
		"missing":       nil,
		"null":          NewValue(nil),
		"wrong type":    NewValue("text"),
		"invalid value": NewValue(func() {}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := RequireValue[float64](value); err == nil {
				t.Fatal("expected strict conversion error")
			}
		})
	}
}

func TestNewValueCopiesInput(t *testing.T) {
	input := map[string][]int{"numbers": {1, 2}}
	value := NewValue(input)

	input["numbers"][0] = 9
	input["added"] = []int{3}

	got := ValueTo[map[string][]int](value)
	want := map[string][]int{"numbers": {1, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected stored value: %#v", got)
	}
}

func TestValueToReturnsCopy(t *testing.T) {
	value := NewValue(map[string][]int{"numbers": {1, 2}})

	first := ValueTo[map[string][]int](value)
	first["numbers"][0] = 9
	first["added"] = []int{3}

	got := ValueTo[map[string][]int](value)
	want := map[string][]int{"numbers": {1, 2}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("stored value was modified through converted value: %#v", got)
	}
}

func TestNewValueNilIsInitialized(t *testing.T) {
	value := NewValue(nil)
	if !value.initialized {
		t.Fatal("nil value was not initialized")
	}
	if !value.IsNil() {
		t.Fatal("expected nil value")
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal nil value: %v", err)
	}
	if string(data) != "null" {
		t.Fatalf("unexpected nil JSON: %s", data)
	}
	if err := json.Unmarshal([]byte(`"changed"`), value); err == nil {
		t.Fatal("expected initialized value to reject unmarshal")
	}
	if !value.IsNil() {
		t.Fatal("failed unmarshal changed initialized nil value")
	}
}

func TestIsNilIncludesTypedNil(t *testing.T) {
	var number *float64
	if !NewValue(number).IsNil() {
		t.Fatal("nil pointer was not nil")
	}
	if !NewValue([]string(nil)).IsNil() {
		t.Fatal("nil slice was not nil")
	}
	if !NewValue(map[string]string(nil)).IsNil() {
		t.Fatal("nil map was not nil")
	}
	n := 2.0
	if NewValue(&n).IsNil() {
		t.Fatal("non-nil pointer was nil")
	}
	if NewValue([]string{}).IsNil() {
		t.Fatal("empty slice was nil")
	}
}

func TestValueJSONInitializesZeroValue(t *testing.T) {
	var value Value
	if err := json.Unmarshal([]byte(`{"name":"worker","count":2}`), &value); err != nil {
		t.Fatalf("unmarshal zero value: %v", err)
	}
	if !value.initialized {
		t.Fatal("decoded value was not initialized")
	}
	got := ValueTo[map[string]any](&value)
	want := map[string]any{"name": "worker", "count": float64(2)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected decoded value: %#v", got)
	}
	data, err := json.Marshal(&value)
	if err != nil {
		t.Fatalf("marshal decoded value: %v", err)
	}
	if string(data) != `{"count":2,"name":"worker"}` {
		t.Fatalf("unexpected round-trip JSON: %s", data)
	}
}

func TestValueRejectsSecondUnmarshalWithoutMutation(t *testing.T) {
	var value Value
	if err := json.Unmarshal([]byte(`{"state":"initial"}`), &value); err != nil {
		t.Fatalf("first unmarshal: %v", err)
	}
	if err := json.Unmarshal([]byte(`{"state":"changed"}`), &value); err == nil {
		t.Fatal("expected second unmarshal to fail")
	}
	got := ValueTo[map[string]any](&value)
	want := map[string]any{"state": "initial"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("second unmarshal changed value: %#v", got)
	}
}

func TestValueFailedUnmarshalLeavesZeroValueInitializable(t *testing.T) {
	var value Value
	if err := json.Unmarshal([]byte(`{"state":`), &value); err == nil {
		t.Fatal("expected invalid JSON to fail")
	}
	if value.initialized {
		t.Fatal("failed unmarshal initialized value")
	}
	if err := json.Unmarshal([]byte(`"ready"`), &value); err != nil {
		t.Fatalf("unmarshal after invalid JSON: %v", err)
	}
	if got := ValueTo[string](&value); got != "ready" {
		t.Fatalf("unexpected value: %q", got)
	}
}

func TestValueMarshalJSONDoesNotMutateStoredValue(t *testing.T) {
	value := NewValue(&mutatingJSONValue{})
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal value: %v", err)
	}
	if string(data) != `{"count":1}` {
		t.Fatalf("unexpected JSON: %s", data)
	}
	if got := ValueTo[*mutatingJSONValue](value); got.Count != 0 {
		t.Fatalf("MarshalJSON changed stored value: %#v", got)
	}
}

func TestValueCopiesUnexportedMutableFields(t *testing.T) {
	input := valueWithPrivateData{
		Name:   "worker",
		hidden: map[string][]int{"numbers": {1, 2}},
	}
	value := NewValue(input)

	input.hidden["numbers"][0] = 9
	first := ValueTo[valueWithPrivateData](value)
	if first.hidden["numbers"][0] != 1 {
		t.Fatalf("stored private field shared constructor input: %#v", first.hidden)
	}

	first.hidden["numbers"][0] = 8
	got := ValueTo[valueWithPrivateData](value)
	if got.hidden["numbers"][0] != 1 {
		t.Fatalf("stored private field shared converted value: %#v", got.hidden)
	}
}
