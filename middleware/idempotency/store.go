package idempotency

import (
	"container/heap"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

var ErrCapacity = errors.New("idempotency: memory store capacity exceeded")

type reservation struct {
	key, token string
	expires    time.Time
	index      int
}
type expiryHeap []*reservation

func (h expiryHeap) Len() int           { return len(h) }
func (h expiryHeap) Less(i, j int) bool { return h[i].expires.Before(h[j].expires) }
func (h expiryHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *expiryHeap) Push(v any)        { r := v.(*reservation); r.index = len(*h); *h = append(*h, r) }
func (h *expiryHeap) Pop() any {
	old := *h
	last := old[len(old)-1]
	old[len(old)-1] = nil
	*h = old[:len(old)-1]
	last.index = -1
	return last
}

type MemoryStore struct {
	mu       sync.Mutex
	keys     map[string]*reservation
	expires  expiryHeap
	capacity int
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{keys: make(map[string]*reservation)} }

// NewMemoryStoreWithCapacity bounds active reservations. Zero is unlimited.
// Expiration is collected on Reserve; no maintenance goroutine is required.
func NewMemoryStoreWithCapacity(n int) (*MemoryStore, error) {
	if n < 0 {
		return nil, errors.New("idempotency: negative capacity")
	}
	s := NewMemoryStore()
	s.capacity = n
	return s, nil
}
func (s *MemoryStore) Reserve(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	_, ok, err := s.ReserveWithToken(ctx, key, ttl)
	return ok, err
}
func (s *MemoryStore) ReserveWithToken(ctx context.Context, key string, ttl time.Duration) (string, bool, error) {
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for len(s.expires) > 0 && !now.Before(s.expires[0].expires) {
		r := heap.Pop(&s.expires).(*reservation)
		delete(s.keys, r.key)
	}
	if _, ok := s.keys[key]; ok {
		return "", false, nil
	}
	if s.capacity > 0 && len(s.keys) >= s.capacity {
		return "", false, ErrCapacity
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", false, err
	}
	value := hex.EncodeToString(token[:])
	r := &reservation{key: key, token: value, expires: now.Add(ttl)}
	heap.Push(&s.expires, r)
	s.keys[key] = r
	return value, true, nil
}
func (s *MemoryStore) remove(key string) {
	if r, ok := s.keys[key]; ok {
		heap.Remove(&s.expires, r.index)
		delete(s.keys, key)
	}
}
func (s *MemoryStore) Release(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.remove(key)
	return nil
}
func (s *MemoryStore) ReleaseWithToken(ctx context.Context, key, token string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.keys[key]; ok && v.token == token {
		s.remove(key)
	}
	return nil
}
