package objects

import (
	"runtime"
	"testing"
	"time"
)

type eofChunk bool

func (c eofChunk) IsEOF() bool { return bool(c) }

func TestPipeRangeUsesBufferedNotifier(t *testing.T) {
	pipe := NewPipe[eofChunk]()
	done := make(chan error, 1)
	go func() {
		done <- pipe.Range(func(eofChunk) {})
	}()

	deadline := time.Now().Add(time.Second)
	for {
		pipe.mu.RLock()
		notifier := pipe.notifier
		pipe.mu.RUnlock()
		if notifier != nil {
			if cap(notifier) != 1 {
				t.Fatalf("notifier must retain one pending wake, capacity=%d", cap(notifier))
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Range did not initialize notifier")
		}
		runtime.Gosched()
	}

	pipe.Push(eofChunk(true))
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Range failed: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Range missed EOF wake")
	}
}

func TestPipeRangeRejectsNilFn(t *testing.T) {
	pipe := NewPipe[eofChunk]()

	err := pipe.Range(nil)
	if err == nil || err.Error() != "nil fn" {
		t.Fatalf("expected nil fn error, got: %v", err)
	}
}

func TestPipeRangeRejectsNilPipe(t *testing.T) {
	var pipe *Pipe[eofChunk]

	err := pipe.Range(func(eofChunk) {})
	if err == nil || err.Error() != "nil pipe" {
		t.Fatalf("expected nil pipe error, got: %v", err)
	}
}

func TestPipeHistoryAllowsNilPipe(t *testing.T) {
	var pipe *Pipe[eofChunk]

	if got := pipe.History(); got != nil {
		t.Fatalf("expected nil history, got: %v", got)
	}
}
