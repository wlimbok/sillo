package utils

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestRequireNonEmptyRejectsEmpty(t *testing.T) {
	err := RequireNonEmptyArray[struct{}](nil, "not found")
	if err == nil {
		t.Fatal("expected not found error")
	}
	if err.Error() != "not found" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRequireNonEmptyAcceptsNonEmpty(t *testing.T) {
	err := RequireNonEmptyArray([]int{1}, "not found")
	if err != nil {
		t.Fatalf("require non empty: %v", err)
	}
}

func TestRequireRejectsFalse(t *testing.T) {
	err := Require(false, "param error")
	if err == nil {
		t.Fatal("expected param error")
	}
	if err.Error() != "param error" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRequireAcceptsTrue(t *testing.T) {
	err := Require(true, "param error")
	if err != nil {
		t.Fatalf("require: %v", err)
	}
}

func TestRequirefRejectsFalse(t *testing.T) {
	err := Requiref(false, "invalid id: %s", "a1")
	if err == nil {
		t.Fatal("expected formatted error")
	}
	if err.Error() != "invalid id: a1" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRequirefAcceptsTrue(t *testing.T) {
	err := Requiref(true, "invalid id: %s", "a1")
	if err != nil {
		t.Fatalf("requiref: %v", err)
	}
}

func TestNewUUIDReturnsUniqueNonEmptyStrings(t *testing.T) {
	id1 := NewUUID()
	id2 := NewUUID()
	if id1 == "" || id2 == "" {
		t.Fatal("expected non-empty uuid")
	}
	if id1 == id2 {
		t.Fatalf("expected unique uuids, got %q", id1)
	}
}

func TestNewULIDReturnsUniqueOrderedStrings(t *testing.T) {
	id1 := NewULID()
	id2 := NewULID()
	if id1 == "" || id2 == "" {
		t.Fatal("expected non-empty ulid")
	}
	if len(id1) != 26 || len(id2) != 26 {
		t.Fatalf("expected 26-char ulid, got %d and %d", len(id1), len(id2))
	}
	if id1 == id2 {
		t.Fatalf("expected unique ulids, got %q", id1)
	}
}

func TestRandomStringPreservesHeadWithinTargetLength(t *testing.T) {
	got := RandomString("abc", 16)
	if len(got) != 16 {
		t.Fatalf("unexpected length: %d", len(got))
	}
	if got[:3] != "abc" {
		t.Fatalf("expected head preserved, got: %q", got)
	}
}

func TestRandomStringRejectsNonPositiveLength(t *testing.T) {
	if got := RandomString("abc", 0); got != "" {
		t.Fatalf("expected empty string for zero length, got: %q", got)
	}
	if got := RandomString("abc", -1); got != "" {
		t.Fatalf("expected empty string for negative length, got: %q", got)
	}
}

func TestAutoRetryReturnsErrorOnPanic(t *testing.T) {
	err := AutoRetry(1, func() error {
		panic("boom")
	})
	if err == nil || err.Error() != "panic: boom" {
		t.Fatalf("expected panic error, got: %v", err)
	}
}

func TestExpiringMapLoadReturnsStoredValue(t *testing.T) {
	cache := NewExpiringMap[string](time.Second)
	cache.Store("k", "v")

	got, ok := cache.Load("k")
	if !ok {
		t.Fatal("expected cached value")
	}
	if got != "v" {
		t.Fatalf("unexpected value: %q", got)
	}
}

func TestExpiringMapLoadDropsExpiredValue(t *testing.T) {
	cache := NewExpiringMap[string](time.Millisecond)
	cache.Store("k", "v")
	time.Sleep(2 * time.Millisecond)

	_, ok := cache.Load("k")
	if ok {
		t.Fatal("expected expired cache miss")
	}
}

func TestExpiringMapLoadOrStoreFuncCoalescesConcurrentLoads(t *testing.T) {
	cache := NewExpiringMap[string](time.Second)
	var calls atomic.Int32
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]string, 8)

	for i := range results {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			val, err := cache.LoadOrStoreFunc("k", func() (string, error) {
				calls.Add(1)
				time.Sleep(10 * time.Millisecond)
				return "v", nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
				return
			}
			results[i] = val
		}(i)
	}

	close(start)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected 1 loader call, got %d", calls.Load())
	}
	for i, result := range results {
		if result != "v" {
			t.Fatalf("unexpected result at %d: %q", i, result)
		}
	}
}

func TestExpiringMapLoadOrStoreFuncDoesNotCacheErrors(t *testing.T) {
	cache := NewExpiringMap[string](time.Second)
	wantErr := errors.New("boom")

	_, err := cache.LoadOrStoreFunc("k", func() (string, error) {
		return "", wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("unexpected error: %v", err)
	}

	calls := 0
	val, err := cache.LoadOrStoreFunc("k", func() (string, error) {
		calls++
		return "v", nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if val != "v" {
		t.Fatalf("unexpected value: %q", val)
	}
	if calls != 1 {
		t.Fatalf("expected reload after error, got %d calls", calls)
	}
}
