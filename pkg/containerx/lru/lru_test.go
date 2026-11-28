package lru

import (
	"sync"
	"testing"
)

func TestConcurrentLoadOrStoreAndEviction(t *testing.T) {
	c := NewLRUCache[int, *int](2)
	var wg sync.WaitGroup
	values := make(chan *int, 100)
	for range 100 {
		wg.Add(1)
		go func() { defer wg.Done(); v := 1; actual, _ := c.LoadOrStore(1, &v); values <- actual; _, _ = c.Get(1) }()
	}
	wg.Wait()
	close(values)
	first, _ := c.Get(1)
	for v := range values {
		if v != first {
			t.Fatal("duplicate value published")
		}
	}
	n := 2
	c.Put(2, &n)
	c.Get(1)
	c.Put(3, &n)
	if _, ok := c.Get(2); ok {
		t.Fatal("wrong eviction")
	}
	if len(c.innerMap) != 2 || c.innerList.Len() != 2 {
		t.Fatal("cache invariant")
	}
}

func BenchmarkLRUConcurrentHit(b *testing.B) {
	c := NewLRUCache[int, int](128)
	for i := 0; i < 128; i++ {
		c.Put(i, i)
	}
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			if _, ok := c.Get(i % 128); !ok {
				b.Fatal("missing")
			}
			i++
		}
	})
}
