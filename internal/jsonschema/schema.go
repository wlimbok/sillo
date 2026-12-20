package jsonschema

import (
	"maps"
	"reflect"
)

const (
	Date     format = "date"
	DateTime format = "date-time"
	Time     format = "time"
	Duration format = "duration"
	Email    format = "email"
	Hostname format = "hostname"
	Ipv4     format = "ipv4"
	Ipv6     format = "ipv6"
	Uuid     format = "uuid"
)

type Value map[string]any

func (v Value) Kind() Kind {
	if v == nil {
		return nil
	}
	k := &kind{
		v: v,
	}
	switch t := v["type"].(type) {
	case []string:
		return EnumKind{kind: k}
	case []any:
		return EnumKind{kind: k}
	case string:
		switch t {
		case "null":
			return NullKind{kind: k}
		case "string":
			return StringKind{kind: k}
		case "number":
			return NumberKind{kind: k}
		case "boolean":
			return BooleanKind{kind: k}
		case "integer":
			return IntegerKind{kind: k}
		case "array":
			return ArrayKind{kind: k}
		case "object":
			return ObjectKind{kind: k}
		}
	case nil:
		if _, ok := v["anyOf"].([]Value); ok {
			return AnyOfKind{kind: k}
		}
		if _, ok := v["anyOf"].([]any); ok {
			return AnyOfKind{kind: k}
		}
	}
	return nil
}

type Kind interface {
	Value(extra ...map[string]any) Value
}

type kind struct {
	v map[string]any
}

func (t kind) Value(extra ...map[string]any) Value {
	for _, v := range extra {
		maps.Copy(t.v, v)
	}
	return t.v
}

func newKind(typ, description string) *kind {
	k := kind{
		v: map[string]any{
			"type": typ,
		},
	}
	if typ == "" {
		delete(k.v, "type")
	}
	if description != "" {
		k.v["description"] = description
	}
	return &k
}

func Null() *NullKind {
	return &NullKind{
		kind: newKind("null", ""),
	}
}

func String(description string) *StringKind {
	return &StringKind{
		kind: newKind("string", description),
	}
}

func Number(description string) *NumberKind {
	return &NumberKind{
		kind: newKind("number", description),
	}
}

func Boolean(description string) *BooleanKind {
	return &BooleanKind{
		kind: newKind("boolean", description),
	}
}

func Integer(description string) *IntegerKind {
	return &IntegerKind{
		kind: newKind("integer", description),
	}
}

func Array(description string, items Value) *ArrayKind {
	if items == nil {
		items = make(Value)
	}
	a := ArrayKind{
		kind: newKind("array", description),
	}
	a.v["items"] = items
	return &a
}

func Object(description string, properties map[string]Value) *ObjectKind {
	if properties == nil {
		properties = make(map[string]Value)
	}
	o := ObjectKind{
		kind: newKind("object", description),
	}
	o.v["properties"] = properties
	return &o
}

func Any(description string) *AnyKind {
	return &AnyKind{
		kind: newKind("", description),
	}
}

func AnyOf(kds ...Kind) *AnyOfKind {
	if kds == nil {
		kds = make([]Kind, 0)
	}
	values := make([]Value, 0, len(kds))
	for _, kd := range kds {
		if isNilKind(kd) {
			continue
		}
		values = append(values, kd.Value())
	}
	return &AnyOfKind{
		kind: &kind{
			v: map[string]any{
				"anyOf": values,
			},
		},
	}
}

func Enum(description string, kds ...Kind) *EnumKind {
	e := EnumKind{
		kind: &kind{
			v: map[string]any{
				"type": []string{},
			},
		},
	}
	for _, kd := range kds {
		if isNilKind(kd) {
			continue
		}
		val := kd.Value()
		if val["type"] == nil {
			continue
		}
		for k, v := range val {
			if k == "description" {
				continue
			}
			if k == "type" {
				switch _v := v.(type) {
				case string:
					e.v["type"] = append(e.v["type"].([]string), _v)
				case []string:
					e.v["type"] = append(e.v["type"].([]string), _v...)
				}
			} else {
				e.v[k] = v
			}
		}
	}
	if description != "" {
		e.v["description"] = description
	}
	return &e
}

func isNilKind(kd Kind) bool {
	if kd == nil {
		return true
	}
	rv := reflect.ValueOf(kd)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

type format string

type NullKind struct {
	*kind
}

type StringKind struct {
	*kind
}

func (s *StringKind) WithPattern(v string) *StringKind {
	s.v["pattern"] = v
	return s
}

func (s *StringKind) WithFormat(v format) *StringKind {
	s.v["format"] = v
	return s
}

func (s *StringKind) WithEnum(v []string) *StringKind {
	s.v["enum"] = v
	return s
}

func (s *StringKind) WithEnumLabels(v map[string]string) *StringKind {
	s.v["x-enum-labels"] = v
	return s
}

func (s *StringKind) WithDefault(v string) *StringKind {
	s.v["default"] = v
	return s
}

type NumberKind struct {
	*kind
}

func (n *NumberKind) WithEnum(v []float64) *NumberKind {
	n.v["enum"] = v
	return n
}

func (n *NumberKind) WithEnumLabels(v map[string]string) *NumberKind {
	n.v["x-enum-labels"] = v
	return n
}

func (n *NumberKind) WithDefault(v float64) *NumberKind {
	n.v["default"] = v
	return n
}

func (n *NumberKind) WithMultipleOf(v float64) *NumberKind {
	n.v["multipleOf"] = v
	return n
}

func (n *NumberKind) WithMaximum(v float64) *NumberKind {
	n.v["maximum"] = v
	return n
}

func (n *NumberKind) WithExclusiveMaximum(v float64) *NumberKind {
	n.v["exclusiveMaximum"] = v
	return n
}

func (n *NumberKind) WithMinimum(v float64) *NumberKind {
	n.v["minimum"] = v
	return n
}

func (n *NumberKind) WithExclusiveMinimum(v float64) *NumberKind {
	n.v["exclusiveMinimum"] = v
	return n
}

type BooleanKind struct {
	*kind
}

func (b *BooleanKind) WithDefault(v bool) *BooleanKind {
	b.v["default"] = v
	return b
}

type IntegerKind struct {
	*kind
}

func (i *IntegerKind) WithEnum(v []int64) *IntegerKind {
	i.v["enum"] = v
	return i
}

func (i *IntegerKind) WithEnumLabels(v map[string]string) *IntegerKind {
	i.v["x-enum-labels"] = v
	return i
}

func (i *IntegerKind) WithDefault(v int64) *IntegerKind {
	i.v["default"] = v
	return i
}

func (i *IntegerKind) WithMultipleOf(v int64) *IntegerKind {
	i.v["multipleOf"] = v
	return i
}

func (i *IntegerKind) WithMaximum(v int64) *IntegerKind {
	i.v["maximum"] = v
	return i
}

func (i *IntegerKind) WithExclusiveMaximum(v int64) *IntegerKind {
	i.v["exclusiveMaximum"] = v
	return i
}

func (i *IntegerKind) WithMinimum(v int64) *IntegerKind {
	i.v["minimum"] = v
	return i
}

func (i *IntegerKind) WithExclusiveMinimum(v int64) *IntegerKind {
	i.v["exclusiveMinimum"] = v
	return i
}

type ArrayKind struct {
	*kind
}

func (a *ArrayKind) WithMinItems(v int64) *ArrayKind {
	a.v["minItems"] = v
	return a
}

func (a *ArrayKind) WithMaxItems(v int64) *ArrayKind {
	a.v["maxItems"] = v
	return a
}

type ObjectKind struct {
	*kind
}

func (o *ObjectKind) WithRequired(v []string) *ObjectKind {
	o.v["required"] = v
	return o
}

func (o *ObjectKind) WithAdditionalBool(v bool) *ObjectKind {
	o.v["additionalProperties"] = v
	return o
}

func (o *ObjectKind) WithAdditionalSchema(v Value) *ObjectKind {
	o.v["additionalProperties"] = v
	return o
}

type AnyKind struct {
	*kind
}
type AnyOfKind struct {
	*kind
}
type EnumKind struct {
	*kind
}
