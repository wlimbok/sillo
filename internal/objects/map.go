package objects

import (
	"maps"
	"sync"
)

type Map[K comparable, V any] struct {
	lc sync.RWMutex
	m  map[K]V
}

func NewMap[K comparable, V any](value map[K]V) *Map[K, V] {
	var v map[K]V
	if value != nil {
		v = value
	} else {
		v = make(map[K]V)
	}
	return &Map[K, V]{
		m: v,
	}
}

func (m *Map[K, V]) Store(value map[K]V) {
	m.lc.Lock()
	defer m.lc.Unlock()
	var v map[K]V
	if value != nil {
		v = value
	} else {
		v = make(map[K]V)
	}
	m.m = v
}

func (m *Map[K, V]) Value() map[K]V {
	m.lc.RLock()
	defer m.lc.RUnlock()
	if m.m == nil {
		return nil
	} else {
		r := make(map[K]V)
		maps.Copy(r, m.m)
		return r
	}
}

func (m *Map[K, V]) Len() int {
	m.lc.RLock()
	defer m.lc.RUnlock()
	return len(m.m)
}

func (m *Map[K, V]) Clear() {
	m.lc.Lock()
	defer m.lc.Unlock()
	m.m = make(map[K]V)
}

func (m *Map[K, V]) Set(k K, v V) {
	m.lc.Lock()
	defer m.lc.Unlock()
	m.m[k] = v
}

func (m *Map[K, V]) SetByFunc(k K, fn func(ov V) (nv V)) {
	m.lc.Lock()
	defer m.lc.Unlock()
	defer func() {
		recover()
	}()
	m.m[k] = fn(m.m[k])
}

func (m *Map[K, V]) Load(k K) V {
	m.lc.RLock()
	defer m.lc.RUnlock()
	return m.m[k]
}

func (m *Map[K, V]) Delete(k K) {
	m.lc.Lock()
	defer m.lc.Unlock()
	delete(m.m, k)
}
