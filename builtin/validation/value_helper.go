package validation

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/wlimbok/sillo/internal/objects"
)

func DereferenceValue(value any) reflect.Value {
	result := reflect.ValueOf(value)
	for result.IsValid() && (result.Kind() == reflect.Interface || result.Kind() == reflect.Pointer) {
		if result.IsNil() {
			return reflect.Value{}
		}
		result = result.Elem()
	}
	return result
}

func IsObjectValue(value reflect.Value) bool {
	if !value.IsValid() {
		return false
	}
	return value.Kind() == reflect.Struct || value.Kind() == reflect.Map && value.Type().Key().Kind() == reflect.String
}

func TypeNameOf(value any) (string, bool) {
	if value == nil {
		return "null", true
	}
	if _, ok := BoolValue(value); ok {
		return "boolean", true
	}
	if _, ok := StringValue(value); ok {
		return "string", true
	}
	if _, ok := NumberValue(value); ok {
		return "number", true
	}
	v := DereferenceValue(value)
	if !v.IsValid() {
		return "null", true
	}
	switch v.Kind() {
	case reflect.Slice, reflect.Array:
		return "array", true
	case reflect.Map, reflect.Struct:
		if IsObjectValue(v) {
			return "object", true
		}
	}
	return "", false
}

func StringValue(value any) (string, bool) {
	v := DereferenceValue(value)
	if !v.IsValid() || v.Kind() != reflect.String {
		return "", false
	}
	return v.String(), true
}

func BoolValue(value any) (bool, bool) {
	v := DereferenceValue(value)
	if !v.IsValid() || v.Kind() != reflect.Bool {
		return false, false
	}
	return v.Bool(), true
}

func NumberValue(value any) (float64, bool) {
	v := DereferenceValue(value)
	if !v.IsValid() {
		return 0, false
	}
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint()), true
	case reflect.Float32, reflect.Float64:
		return v.Convert(reflect.TypeFor[float64]()).Float(), true
	default:
		return 0, false
	}
}

func ValueLength(value any) (int, bool) {
	v := DereferenceValue(value)
	if !v.IsValid() {
		return 0, false
	}
	switch v.Kind() {
	case reflect.String:
		return utf8.RuneCountInString(v.String()), true
	case reflect.Slice, reflect.Array:
		return v.Len(), true
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return 0, false
		}
		return v.Len(), true
	case reflect.Struct:
		return len(StructObjectFields(v.Type())), true
	default:
		return 0, false
	}
}

func ValueEmpty(value any) (bool, bool) {
	// 带类型的空指针和 TypeOf 一样是 null。
	if value == nil || !DereferenceValue(value).IsValid() {
		return true, true
	}
	length, ok := ValueLength(value)
	if !ok {
		return false, false
	}
	return length == 0, true
}

func ArrayToSlice(array reflect.Value) []any {
	result := make([]any, array.Len())
	for index := 0; index < array.Len(); index++ {
		result[index] = array.Index(index).Interface()
	}
	return result
}

func StringField(object reflect.Value, keys ...string) (string, error) {
	value, exists := MapField(object, keys...)
	if !exists {
		return "", nil
	}
	text, ok := StringValue(value)
	if !ok {
		return "", fmt.Errorf("field %s must be string", keys[0])
	}
	return text, nil
}

func BoolField(object reflect.Value, keys ...string) (bool, error) {
	value, exists := MapField(object, keys...)
	if !exists {
		return false, nil
	}
	result, ok := BoolValue(value)
	if !ok {
		return false, fmt.Errorf("field %s must be boolean", keys[0])
	}
	return result, nil
}

func IntField(object reflect.Value, keys ...string) (int, error) {
	value, exists := MapField(object, keys...)
	if !exists {
		return 0, nil
	}
	number, ok := NumberValue(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("field %s must be a number", keys[0])
	}
	number = math.Trunc(number)
	if number >= float64(math.MaxInt) {
		return math.MaxInt, nil
	}
	if number < float64(math.MinInt) {
		return math.MinInt, nil
	}
	return int(number), nil
}

// MapField 按对象键读取。map 和 struct 都走 ObjectField，struct 不使用 MapIndex。
// MapField reads by object key. Maps and structs both use ObjectField. A struct does not use MapIndex.
func MapField(object reflect.Value, keys ...string) (any, bool) {
	for _, key := range keys {
		value, exists := ObjectField(object, key)
		if !exists {
			continue
		}
		return value.Interface(), true
	}
	return nil, false
}

func SelectValuePath(value any, path string) (any, bool, error) {
	segments, err := parseValuePath(path)
	if err != nil {
		return nil, false, err
	}
	current := value
	for _, segment := range segments {
		current = UnwrapValue(current)
		v := DereferenceValue(current)
		if segment.array {
			if !v.IsValid() || (v.Kind() != reflect.Slice && v.Kind() != reflect.Array) {
				return nil, false, valueShapeError("value is not an array")
			}
			if segment.index < 0 || segment.index >= v.Len() {
				return nil, false, nil
			}
			current = v.Index(segment.index).Interface()
			continue
		}
		if !IsObjectValue(v) {
			return nil, false, valueShapeError("value is not an object")
		}
		field, exists := ObjectField(v, segment.key)
		if !exists {
			return nil, false, nil
		}
		current = field.Interface()
	}
	return UnwrapValue(current), true, nil
}

func UnwrapValue(value any) any {
	if wrapped, ok := value.(*objects.Value); ok {
		return objects.ValueTo[any](wrapped)
	}
	return value
}

func ValueEqual(left, right any) bool {
	left = UnwrapValue(left)
	right = UnwrapValue(right)
	// 数字、字符串和布尔先解开指针再比较，和 TypeOf 一样。
	if leftNumber, ok := NumberValue(left); ok {
		rightNumber, ok := NumberValue(right)
		return ok && leftNumber == rightNumber
	}
	if leftString, ok := StringValue(left); ok {
		rightString, ok := StringValue(right)
		return ok && leftString == rightString
	}
	if leftBool, ok := BoolValue(left); ok {
		rightBool, ok := BoolValue(right)
		return ok && leftBool == rightBool
	}
	return valueContainerEqual(left, right)
}

// 对象按字段比，map 和结构体用同一套字段名。数组逐项比。nil 和空容器不相等。
func valueContainerEqual(left, right any) bool {
	lv := DereferenceValue(left)
	rv := DereferenceValue(right)
	if !lv.IsValid() || !rv.IsValid() {
		return !lv.IsValid() && !rv.IsValid()
	}
	if kind, nilContainer := nilJSONContainer(lv); nilContainer {
		other, otherNil := nilJSONContainer(rv)
		return otherNil && kind == other
	}
	if _, nilContainer := nilJSONContainer(rv); nilContainer {
		return false
	}
	if equal, compared := equalObjects(lv, rv); compared {
		return equal
	}
	if equal, compared := equalArrays(lv, rv); compared {
		return equal
	}
	return reflect.DeepEqual(left, right)
}

func nilJSONContainer(value reflect.Value) (string, bool) {
	switch value.Kind() {
	case reflect.Slice:
		if value.IsNil() {
			return "array", true
		}
	case reflect.Map:
		if value.IsNil() && value.Type().Key().Kind() == reflect.String {
			return "object", true
		}
	}
	return "", false
}

func objectFieldValues(object reflect.Value) (map[string]any, bool) {
	switch object.Kind() {
	case reflect.Map:
		if object.IsNil() || object.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		fields := make(map[string]any, object.Len())
		for _, key := range object.MapKeys() {
			fields[key.String()] = object.MapIndex(key).Interface()
		}
		return fields, true
	case reflect.Struct:
		fields := make(map[string]any, object.NumField())
		for _, field := range StructObjectFields(object.Type()) {
			fields[field.Name] = object.Field(field.Index).Interface()
		}
		return fields, true
	default:
		return nil, false
	}
}

func equalObjects(left, right reflect.Value) (bool, bool) {
	leftFields, leftObject := objectFieldValues(left)
	rightFields, rightObject := objectFieldValues(right)
	if !leftObject && !rightObject {
		return false, false
	}
	if !leftObject || !rightObject || len(leftFields) != len(rightFields) {
		return false, true
	}
	for name, value := range leftFields {
		other, exists := rightFields[name]
		if !exists || !ValueEqual(value, other) {
			return false, true
		}
	}
	return true, true
}

func equalArrays(left, right reflect.Value) (bool, bool) {
	leftArray := arrayValue(left)
	rightArray := arrayValue(right)
	if !leftArray.IsValid() && !rightArray.IsValid() {
		return false, false
	}
	if !leftArray.IsValid() || !rightArray.IsValid() || leftArray.Len() != rightArray.Len() {
		return false, true
	}
	for index := 0; index < leftArray.Len(); index++ {
		if !ValueEqual(leftArray.Index(index).Interface(), rightArray.Index(index).Interface()) {
			return false, true
		}
	}
	return true, true
}

func arrayValue(value reflect.Value) reflect.Value {
	switch value.Kind() {
	case reflect.Slice:
		if value.IsNil() {
			return reflect.Value{}
		}
		return value
	case reflect.Array:
		return value
	default:
		return reflect.Value{}
	}
}

func MatchesValueWhere(value any, where map[string]any) (bool, error) {
	for path, expected := range where {
		actual, exists, err := SelectValuePath(value, path)
		if err != nil {
			return false, err
		}
		if !exists || !ValueEqual(actual, expected) {
			return false, nil
		}
	}
	return true, nil
}

// MatchArrayItemWhere 判断数组里的一项。路径写错时失败。这一项的形状对不上路径时不算匹配，不失败。
// MatchArrayItemWhere reports whether one array item matches where. A bad path fails. An item whose shape does not fit the path does not match, and that is not a failure.
func MatchArrayItemWhere(value any, where map[string]any) (bool, error) {
	matched, err := MatchesValueWhere(value, where)
	var shape valueShapeError
	if errors.As(err, &shape) {
		return false, nil
	}
	return matched, err
}

type valueShapeError string

func (e valueShapeError) Error() string { return string(e) }

type valuePathSegment struct {
	key   string
	index int
	array bool
}

func parseValuePath(path string) ([]valuePathSegment, error) {
	if path == "" {
		return nil, fmt.Errorf("path is required")
	}
	// $ 只是根前缀。后面的点照常解析，所以 $..a 和 $. 与 a..b、a. 一样非法。
	// $ is only the root prefix. A following dot is parsed normally, so $..a and $. are invalid like a..b and a.
	if path[0] == '$' {
		path = path[1:]
	}
	segments := []valuePathSegment{}
	for len(path) > 0 {
		switch path[0] {
		case '.':
			path = path[1:]
			if path == "" || path[0] == '.' {
				return nil, fmt.Errorf("invalid path")
			}
		case '[':
			segment, rest, err := parseBracketPathSegment(path)
			if err != nil {
				return nil, err
			}
			segments = append(segments, segment)
			path = rest
		default:
			end := 0
			for end < len(path) && path[end] != '.' && path[end] != '[' {
				end++
			}
			if end == 0 {
				return nil, fmt.Errorf("invalid path")
			}
			segments = append(segments, valuePathSegment{key: path[:end]})
			path = path[end:]
		}
	}
	return segments, nil
}

func parseBracketPathSegment(path string) (valuePathSegment, string, error) {
	if len(path) < 3 {
		return valuePathSegment{}, "", fmt.Errorf("invalid path")
	}
	if path[1] == '\'' || path[1] == '"' {
		quote := path[1]
		key := make([]byte, 0, len(path))
		for index := 2; index < len(path); index++ {
			if path[index] == '\\' {
				if index+1 >= len(path) {
					return valuePathSegment{}, "", fmt.Errorf("invalid path")
				}
				key = append(key, path[index+1])
				index++
				continue
			}
			if path[index] == quote {
				if index+1 >= len(path) || path[index+1] != ']' {
					return valuePathSegment{}, "", fmt.Errorf("invalid path")
				}
				return valuePathSegment{key: string(key)}, path[index+2:], nil
			}
			key = append(key, path[index])
		}
		return valuePathSegment{}, "", fmt.Errorf("invalid path")
	}
	end := 1
	for end < len(path) && path[end] != ']' {
		end++
	}
	if end >= len(path) || end == 1 {
		return valuePathSegment{}, "", fmt.Errorf("invalid path")
	}
	number, err := strconv.ParseFloat(path[1:end], 64)
	if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
		return valuePathSegment{}, "", fmt.Errorf("array path index must be a number")
	}
	number = math.Trunc(number)
	if number >= float64(math.MaxInt) {
		return valuePathSegment{index: math.MaxInt, array: true}, path[end+1:], nil
	}
	if number < float64(math.MinInt) {
		number = float64(math.MinInt)
	}
	return valuePathSegment{index: int(number), array: true}, path[end+1:], nil
}

// ObjectField 读取 object 里已经存在的 key。object 是 map 或 struct。
// struct 只看直接字段，不摊开匿名嵌入。字段名和 encoding/json 相同：tag 整段是 "-" 的字段不出现；json 名有效就用它，否则用 Go 字段名。
// ObjectField reads an existing key from object. object is a map or a struct.
// A struct exposes only its direct fields and does not expand an anonymous embed. A field name is the encoding/json name: a tag that is exactly "-" is absent, a valid json name is used, and otherwise the Go field name is used.
func ObjectField(object reflect.Value, key string) (reflect.Value, bool) {
	switch object.Kind() {
	case reflect.Map:
		value := object.MapIndex(reflect.ValueOf(key).Convert(object.Type().Key()))
		return value, value.IsValid()
	case reflect.Struct:
		for _, field := range StructObjectFields(object.Type()) {
			if field.Name == key {
				return object.Field(field.Index), true
			}
		}
	}
	return reflect.Value{}, false
}

// StructObjectField 是结构体对象的一个直接字段。Name 是它在对象里的字段名。
// StructObjectField is one direct field of a struct object. Name is that field's object name.
type StructObjectField struct {
	Name  string
	Index int
}

// StructObjectFields 返回结构体对象的直接字段，顺序是字段声明顺序。匿名嵌入不摊开。
// 同名时和 encoding/json 一样：同一层里有且只有一个带 json 名的留下，其余同名组合整组不出现。
// StructObjectFields returns the direct fields of a struct object, in declaration order. Anonymous embeds are not expanded.
// A repeated name follows encoding/json: at one level, a single tagged field remains, and any other tie is absent.
func StructObjectFields(objectType reflect.Type) []StructObjectField {
	type candidate struct {
		name   string
		index  int
		tagged bool
	}
	found := make([]candidate, 0, objectType.NumField())
	for index := 0; index < objectType.NumField(); index++ {
		field := objectType.Field(index)
		if field.PkgPath != "" {
			continue
		}
		tag := field.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		tagged := validJSONFieldName(name)
		if !tagged {
			name = field.Name
		}
		found = append(found, candidate{name: name, index: index, tagged: tagged})
	}
	fields := make([]StructObjectField, 0, len(found))
	for _, field := range found {
		same := make([]candidate, 0, 1)
		for _, other := range found {
			if other.name == field.name {
				same = append(same, other)
			}
		}
		if len(same) == 1 {
			fields = append(fields, StructObjectField{Name: field.name, Index: field.index})
			continue
		}
		taggedIndex := -1
		taggedCount := 0
		for _, other := range same {
			if other.tagged {
				taggedCount++
				taggedIndex = other.index
			}
		}
		if taggedCount != 1 || field.index != taggedIndex {
			continue
		}
		fields = append(fields, StructObjectField{Name: field.name, Index: field.index})
	}
	return fields
}

func validJSONFieldName(name string) bool {
	if name == "" {
		return false
	}
	for _, char := range name {
		switch {
		case strings.ContainsRune("!#$%&()*+-./:;<=>?@[]^_{|}~ ", char):
		case !unicode.IsLetter(char) && !unicode.IsDigit(char):
			return false
		}
	}
	return true
}
