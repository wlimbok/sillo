package utils

import (
	"errors"
	"fmt"
	"math/rand"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"
)

func NewUUID() string {
	return uuid.NewString()
}

func NewULID() string {
	return ulid.Make().String()
}

func RandomString(head string, length int) string {
	if length <= 0 {
		return ""
	}
	timeStamp := time.Now().UnixMilli()
	timeStampStr := strconv.FormatInt(timeStamp, 10)
	needed := length - len(head) - len(timeStampStr)
	if needed < 0 {
		needed = 0
	}
	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, needed)
	for i := range b {
		b[i] = charset[rand.Intn(len(charset))]
	}
	res := head + timeStampStr + string(b)
	return res[:length]
}

func AutoRetry(times int, fn func() error) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("panic: %v", e)
		}
	}()
	count := 0
	for count < times {
		count++
		err = fn()
		if err == nil {
			break
		}
	}
	return
}

func RequireNonEmptyArray[T any](src []T, message string) error {
	if len(src) == 0 {
		return errors.New(message)
	}
	return nil
}

func RequireArrayLength[T any](src []T, message string, length int) error {
	if len(src) != length {
		return errors.New(message)
	}
	return nil
}

func RequireValidValueMap[K comparable, V any](src map[K]V, message string, validate func(V) bool, keys ...K) error {
	if len(keys) == 0 {
		for _, v := range src {
			if !validate(v) {
				return errors.New(message)
			}
		}
	} else {
		for _, k := range keys {
			v, exists := src[k]
			if !exists || !validate(v) {
				return errors.New(message)
			}
		}
	}
	return nil
}

func RejectUnknownKeysMap[K comparable, V any](src map[K]V, message string, allowed ...K) error {
	allow := make(map[K]struct{}, len(allowed))
	for _, key := range allowed {
		allow[key] = struct{}{}
	}
	unknown := make([]K, 0, len(src))
	for key := range src {
		if _, exist := allow[key]; !exist {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	return fmt.Errorf("%s: %v", message, unknown)
}

func RequireAllowedKeyValueMap[K, V comparable](src map[K]V, message string, key K, allowed ...V) error {
	if _, exist := src[key]; !exist {
		return fmt.Errorf("%s: key %v not found", message, key)
	}
	if len(allowed) == 0 {
		return fmt.Errorf("%s: no allowed values specified for key %v", message, key)
	}
	allow := make(map[V]struct{}, len(allowed))
	for _, v := range allowed {
		allow[v] = struct{}{}
	}
	if _, exist := allow[src[key]]; !exist {
		return fmt.Errorf("%s: %v", message, src[key])
	}
	return nil
}

func Require(ok bool, message string) error {
	if !ok {
		return errors.New(message)
	}
	return nil
}

func Requiref(ok bool, format string, args ...any) error {
	if !ok {
		return fmt.Errorf(format, args...)
	}
	return nil
}
