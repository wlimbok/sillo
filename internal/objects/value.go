package objects

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"reflect"
	"unsafe"

	"github.com/wlimbok/sillo/internal/utils"
)

// Value 是一次初始化的只读值容器；构造和读取都会隔离内部数据。
type Value struct {
	v           any
	initialized bool
}

// NewValue 复制输入并创建一个不可变 Value，nil 也会被视为已初始化值。
func NewValue(v any) *Value {
	s := &Value{initialized: true}
	s.set(v)
	return s
}

// ValueTo 将 Value 复制并转换为目标类型；nil Value 返回目标类型零值。
func ValueTo[T any](s *Value) (t T) {
	if s == nil {
		return
	}
	v := s.get()
	if v == nil {
		return
	}
	if typed, ok := v.(T); ok {
		return typed
	}
	if converted, ok := convertValue[T](v); ok {
		return converted
	}
	b, _ := json.Marshal(v)
	json.Unmarshal(b, &t)
	return
}

// RequireValue 将 Value 转换为目标类型；缺失、null 和转换失败都会返回错误。
func RequireValue[T any](s *Value) (T, error) {
	var result T
	if s == nil {
		return result, errors.New("value is missing")
	}
	if s.IsNil() {
		return result, errors.New("value is null")
	}
	value := s.get()
	if typed, ok := value.(T); ok {
		return typed, nil
	}
	if converted, ok := convertValue[T](value); ok {
		return converted, nil
	}
	data, err := json.Marshal(value)
	if err != nil {
		return result, fmt.Errorf("encode value: %w", err)
	}
	if err := json.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("decode value: %w", err)
	}
	return result, nil
}

func convertValue[T any](value any) (T, bool) {
	var result T
	if value == nil {
		return result, false
	}
	targetType := reflect.TypeFor[T]()
	valueOf := reflect.ValueOf(value)
	valueType := valueOf.Type()
	if valueType.AssignableTo(targetType) {
		return valueOf.Interface().(T), true
	}
	if !valueType.ConvertibleTo(targetType) {
		return result, false
	}
	if !safeReflectConversion(valueType.Kind(), targetType.Kind()) {
		return result, false
	}
	converted := valueOf.Convert(targetType)
	return converted.Interface().(T), true
}

func safeReflectConversion(from, to reflect.Kind) bool {
	if from == to {
		return true
	}
	return isNumberKind(from) && isNumberKind(to)
}

func isNumberKind(kind reflect.Kind) bool {
	switch kind {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	default:
		return false
	}
}

func validateValue(v any) (valid bool) {
	val := reflect.ValueOf(v)

	if !val.IsValid() {
		valid = true
		return
	}

	// 多层解引用
	for val.Kind() == reflect.Ptr {
		if val.IsNil() {
			return
		}
		val = val.Elem()
	}
	switch val.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		valid = true
		return

	case reflect.Slice, reflect.Array:
		for i := 0; i < val.Len(); i++ {
			if !validateValue(val.Index(i).Interface()) {
				return
			}
		}
		valid = true
		return

	case reflect.Map:
		if val.Type().Key().Kind() != reflect.String {
			return
		}
		for _, key := range val.MapKeys() {
			if !validateValue(val.MapIndex(key).Interface()) {
				return
			}
		}
		valid = true
		return

	case reflect.Struct:
		// 遍历导出字段
		t := val.Type()
		for i := 0; i < val.NumField(); i++ {
			if t.Field(i).PkgPath != "" { // 非导出字段
				continue
			}
			if !validateValue(val.Field(i).Interface()) {
				return
			}
		}
		valid = true
		return

	default:
		return
	}
}

func deepCopyValue(val reflect.Value) reflect.Value {
	if !val.IsValid() {
		return val
	}

	// 先处理 interface 层
	if val.Kind() == reflect.Interface {
		if val.IsNil() {
			return reflect.Zero(val.Type())
		}
		inner := deepCopyValue(val.Elem())
		// 包装回 interface
		return inner.Convert(val.Type())
		// return reflect.ValueOf(inner.Interface()).Convert(val.Type())
	}

	// 保留指针结构
	if val.Kind() == reflect.Ptr {
		if val.IsNil() {
			return reflect.Zero(val.Type())
		}
		// 新建相同类型指针，并递归拷贝内容
		ptrCopy := reflect.New(val.Type().Elem())
		ptrCopy.Elem().Set(deepCopyValue(val.Elem()))
		return ptrCopy
	}

	switch val.Kind() {
	case reflect.Bool, reflect.String,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return val

	case reflect.Slice:
		if val.IsNil() {
			return reflect.Zero(val.Type())
		}
		sliceCopy := reflect.MakeSlice(val.Type(), val.Len(), val.Cap())
		for i := 0; i < val.Len(); i++ {
			sliceCopy.Index(i).Set(deepCopyValue(val.Index(i)))
		}
		return sliceCopy

	case reflect.Array:
		arrayCopy := reflect.New(val.Type()).Elem()
		for i := 0; i < val.Len(); i++ {
			arrayCopy.Index(i).Set(deepCopyValue(val.Index(i)))
		}
		return arrayCopy

	case reflect.Map:
		if val.Type().Key().Kind() != reflect.String {
			// panic("deepCopy: only map[string]any supported")
			// 强制只支持 map[string]any，其它直接返回合法 nil
			// return reflect.Zero(reflect.TypeOf(map[string]any(nil)))
			return reflect.Zero(val.Type())
		}
		if val.IsNil() {
			return reflect.Zero(val.Type())
		}
		mapCopy := reflect.MakeMapWithSize(val.Type(), val.Len())
		for _, key := range val.MapKeys() {
			mapCopy.SetMapIndex(key, deepCopyValue(val.MapIndex(key)))
		}
		return mapCopy

	case reflect.Struct:
		// 先创建可寻址副本，再递归替换全部字段，避免未导出字段保留共享引用。
		copy := reflect.New(val.Type()).Elem()
		copy.Set(val)
		for i := 0; i < copy.NumField(); i++ {
			field := copy.Field(i)
			writable := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem()
			writable.Set(deepCopyValue(writable))
		}
		return copy

	default:
		// panic("deepCopy: unsupported kind " + val.Kind().String())
		return reflect.Zero(val.Type())
	}
}

func (s Value) IsNil() bool {
	if s.v == nil {
		return true
	}
	rv := reflect.ValueOf(s.v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

func (s Value) MarshalJSON() ([]byte, error) {
	return json.Marshal(s.get())
}

func (s *Value) UnmarshalJSON(data []byte) error {
	if s == nil {
		return errors.New("nil value")
	}
	if s.initialized {
		return errors.New("value is immutable")
	}
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	if err := utils.Require(validateValue(v), "invalid data"); err != nil {
		return err
	}
	s.v = v
	s.initialized = true
	return nil
}

func (s *Value) set(v any) {
	defer func() {
		err := recover()
		if err != nil {
			log.Println("value set err: ", err)
		}
	}()
	_v := deepCopyValue(reflect.ValueOf(v))
	if !_v.IsValid() {
		s.v = nil
	} else {
		s.v = _v.Interface()
	}
}

func (s Value) get() any {
	defer func() {
		err := recover()
		if err != nil {
			log.Println("value get err: ", err)
		}
	}()
	_v := deepCopyValue(reflect.ValueOf(s.v))
	if !_v.IsValid() {
		return nil
	} else {
		return _v.Interface()
	}
}
