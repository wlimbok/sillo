package objects

import (
	"fmt"
	"log"
	"reflect"
	"sync"
)

type Chunk interface {
	IsEOF() bool
}

func isEOF(chunk Chunk) bool {
	// 检查接口是否为nil
	if chunk == nil {
		return false
	}

	// 检查动态值是否为nil
	val := reflect.ValueOf(chunk)
	if val.Kind() == reflect.Ptr && val.IsNil() {
		return false
	}

	return chunk.IsEOF()
}

type Pipe[T Chunk] struct {
	mu       sync.RWMutex
	cache    *Slice[T]
	history  *Slice[T]
	notifier chan struct{}
	closed   bool
}

func NewPipe[T Chunk]() *Pipe[T] {
	return &Pipe[T]{
		cache:   NewSlice[T](),
		history: NewSlice[T](),
	}
}

func (pp *Pipe[T]) Range(fn func(T)) (err error) {
	if pp == nil {
		return fmt.Errorf("nil pipe")
	}
	if fn == nil {
		return fmt.Errorf("nil fn")
	}
	pp.mu.Lock()
	if pp.closed || pp.cache == nil {
		pp.mu.Unlock()
		return
	}
	pp.notifier = make(chan struct{}, 1)
	notifier := pp.notifier
	pp.mu.Unlock()
	defer func() {
		if _err := recover(); _err != nil {
			err = fmt.Errorf("%v", _err)
		}
		pp.mu.Lock()
		if !pp.closed {
			pp.closed = true
			close(notifier)
		}
		pp.mu.Unlock()
	}()
	c := make(chan T)
	go func() {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("------pipe range panic------\n\n%v", err)
			}
		}()
		var t T
		for !isEOF(t) {
			if pp.cache.Len() > 0 {
				t = pp.cache.Shift()
				c <- t
			} else {
				<-notifier
			}
		}
		close(c)
	}()
	for t := range c {
		fn(t)
	}
	return
}

func (pp *Pipe[T]) History() []T {
	if pp == nil {
		return nil
	}
	if pp.history == nil {
		return nil
	}
	return pp.history.Value()
}

func (pp *Pipe[T]) Push(t T) {
	if pp == nil {
		return
	}
	pp.mu.Lock()
	defer pp.mu.Unlock()
	if pp.closed || pp.cache == nil || pp.history == nil || (pp.history.Len() > 0 && isEOF(pp.history.Load(pp.history.Len()-1))) {
		return
	}
	pp.history.Push(t)
	pp.cache.Push(t)
	if pp.notifier != nil {
		select {
		case pp.notifier <- struct{}{}:
		default:
		}
	}
}

type KVS[K comparable, V any] struct {
	Key K `json:"key"`
	Val V `json:"val"`
}
