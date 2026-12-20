package objects

import (
	"sync"
)

type Slice[T any] struct {
	lc sync.RWMutex
	s  []T
}

func NewSlice[T any](elems ...T) *Slice[T] {
	var vs []T
	if len(elems) > 0 {
		vs = elems
	} else {
		vs = []T{}
	}
	return &Slice[T]{s: vs}
}

func (s *Slice[T]) Store(value []T) {
	s.lc.Lock()
	defer s.lc.Unlock()
	var v []T
	if len(value) > 0 {
		v = value
	} else {
		v = []T{}
	}
	s.s = v
}

func (s *Slice[T]) Value() []T {
	s.lc.RLock()
	defer s.lc.RUnlock()
	if s.s == nil {
		return nil
	} else {
		r := make([]T, len(s.s))
		copy(r, s.s)
		return r
	}
}

func (s *Slice[T]) Len() int {
	s.lc.RLock()
	defer s.lc.RUnlock()
	return len(s.s)
}

func (s *Slice[T]) Clear() {
	s.lc.Lock()
	defer s.lc.Unlock()
	s.s = []T{}
}

func (s *Slice[T]) Set(index int, elem T) {
	if index < 0 {
		index = 0
	}
	s.lc.Lock()
	defer s.lc.Unlock()
	if index >= len(s.s) {
		_s := make([]T, index-len(s.s), index-len(s.s)+1)
		_s = append(_s, elem)
		s.s = append(s.s, _s...)
		return
	}
	s.s[index] = elem
}

func (s *Slice[T]) SetByFunc(index int, fn func(ov T) (nv T)) {
	if index < 0 {
		index = 0
	}
	s.lc.Lock()
	defer s.lc.Unlock()
	defer func() {
		recover()
	}()
	if index >= len(s.s) {
		var elem T
		_s := make([]T, index-len(s.s), index-len(s.s)+1)
		_s = append(_s, fn(elem))
		s.s = append(s.s, _s...)
		return
	}
	s.s[index] = fn(s.s[index])
}

func (s *Slice[T]) Load(index int) (elem T) {
	if index < 0 {
		index = 0
	}
	s.lc.RLock()
	defer s.lc.RUnlock()
	if index >= len(s.s) {
		return
	}
	elem = s.s[index]
	return
}

func (s *Slice[T]) Delete(index int) {
	if index < 0 {
		index = 0
	}
	if index >= len(s.s) {
		return
	}
	s.lc.Lock()
	defer s.lc.Unlock()
	_s := s.s[:index]
	_s = append(_s, s.s[index+1:]...)
	s.s = _s
}

func (s *Slice[T]) DeleteFunc(fn func(elem T) bool) {
	s.lc.Lock()
	defer s.lc.Unlock()
	_s := []T{}
	for _, v := range s.s {
		if !fn(v) {
			_s = append(_s, v)
		}
	}
	s.s = _s
}

func (s *Slice[T]) Unshift(elems ...T) {
	if len(elems) > 0 {
		s.lc.Lock()
		defer s.lc.Unlock()
		s.s = append(elems, s.s...)
	}
}

func (s *Slice[T]) Push(elems ...T) {
	if len(elems) > 0 {
		s.lc.Lock()
		defer s.lc.Unlock()
		s.s = append(s.s, elems...)
	}
}

func (s *Slice[T]) Shift() T {
	s.lc.Lock()
	defer s.lc.Unlock()
	var v T
	if len(s.s) == 0 {
		return v
	}
	v = s.s[0]
	s.s = s.s[1:]
	return v
}

func (s *Slice[T]) Pop() T {
	s.lc.Lock()
	defer s.lc.Unlock()
	var v T
	i := len(s.s)
	if i == 0 {
		return v
	}
	v = s.s[i-1]
	s.s = s.s[:i-1]
	return v
}
