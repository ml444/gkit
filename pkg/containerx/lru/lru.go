// Package lru provides a concurrency-safe, capacity-bounded LRU cache.
package lru

import (
	"container/list"
	"sync"
)

type LRUCache[K comparable, V any] struct {
	mu        sync.Mutex
	size      int
	innerList *list.List
	innerMap  map[K]*list.Element
}
type entry[K comparable, V any] struct {
	key   K
	value V
}

func NewLRUCache[K comparable, V any](size int) *LRUCache[K, V] {
	return &LRUCache[K, V]{size: max(size, 0), innerList: list.New(), innerMap: make(map[K]*list.Element)}
}
func (c *LRUCache[K, V]) Get(key K) (value V, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, found := c.innerMap[key]; found {
		c.innerList.MoveToFront(e)
		return e.Value.(*entry[K, V]).value, true
	}
	return
}
func (c *LRUCache[K, V]) put(key K, value V) bool {
	if e, ok := c.innerMap[key]; ok {
		e.Value.(*entry[K, V]).value = value
		c.innerList.MoveToFront(e)
		return false
	}
	if c.size == 0 {
		return true
	}
	c.innerMap[key] = c.innerList.PushFront(&entry[K, V]{key, value})
	if c.innerList.Len() > c.size {
		e := c.innerList.Back()
		delete(c.innerMap, e.Value.(*entry[K, V]).key)
		c.innerList.Remove(e)
		return true
	}
	return false
}
func (c *LRUCache[K, V]) Put(key K, value V) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.put(key, value)
}

// LoadOrStore atomically returns the existing value, or stores the supplied one.
// Non-positive capacity disables retention. Stored values must provide their own synchronization.
func (c *LRUCache[K, V]) LoadOrStore(key K, value V) (actual V, loaded bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.innerMap[key]; ok {
		c.innerList.MoveToFront(e)
		return e.Value.(*entry[K, V]).value, true
	}
	c.put(key, value)
	return value, false
}
