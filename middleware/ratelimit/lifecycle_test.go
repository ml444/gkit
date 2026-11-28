package ratelimit

import (
	"sync"
	"sync/atomic"
	"testing"
)

func TestConcurrentWindowResetAndClose(t *testing.T) {
	p := newPeriodLimit(100, 10)
	p.timestamp.Store(0)
	p.count.Store(99)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !p.over(1000) {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if accepted.Load() != 10 {
		t.Fatalf("accepted %d", accepted.Load())
	}
	s := NewMemoryStore(0)
	for range 20 {
		wg.Add(1)
		go func() { defer wg.Done(); s.Close() }()
	}
	wg.Wait()
}
