package utils

import (
	"sync"
	"time"
)

type expiringMapEntry[V any] struct {
	val       V
	expiresAt time.Time
}

type ExpiringMap[V any] struct {
	ttl      time.Duration
	m        sync.Map
	inflight sync.Map
	errs     sync.Map
}

func NewExpiringMap[V any](ttl time.Duration) *ExpiringMap[V] {
	return &ExpiringMap[V]{ttl: ttl}
}

func (c *ExpiringMap[V]) Load(key string) (val V, ok bool) {
	entryAny, ok := c.m.Load(key)
	if !ok {
		return val, false
	}
	entry := entryAny.(expiringMapEntry[V])
	if time.Now().After(entry.expiresAt) {
		c.m.Delete(key)
		return val, false
	}
	return entry.val, true
}

func (c *ExpiringMap[V]) Store(key string, val V) {
	c.m.Store(key, expiringMapEntry[V]{
		val:       val,
		expiresAt: time.Now().Add(c.ttl),
	})
	c.errs.Delete(key)
}

func (c *ExpiringMap[V]) Delete(key string) {
	c.m.Delete(key)
	c.errs.Delete(key)
}

func (c *ExpiringMap[V]) LoadOrStoreFunc(key string, load func() (V, error)) (val V, err error) {
	if val, ok := c.Load(key); ok {
		return val, nil
	}

	callAny, loaded := c.inflight.LoadOrStore(key, make(chan struct{}))
	done := callAny.(chan struct{})
	if loaded {
		<-done
		errAny, ok := c.errs.Load(key)
		if ok {
			return val, errAny.(error)
		}
		val, _ = c.Load(key)
		return val, nil
	}

	defer c.inflight.Delete(key)
	c.errs.Delete(key)

	val, err = load()
	if err == nil {
		c.Store(key, val)
	} else {
		c.errs.Store(key, err)
	}
	close(done)
	return
}
