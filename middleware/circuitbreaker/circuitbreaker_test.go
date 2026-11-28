package circuitbreaker

import (
	"context"
	"testing"
	"time"
)

func TestStaleCompletionAndProbe(t *testing.T) {
	b := newBreaker(1, time.Hour)
	old, ok := b.allow()
	if !ok {
		t.Fatal("closed")
	}
	b.record(old, false)
	b.record(old, true)
	if _, ok = b.allow(); ok {
		t.Fatal("stale success closed breaker")
	}
	b.openedAt = time.Now().Add(-2 * time.Hour)
	probe, ok := b.allow()
	if !ok {
		t.Fatal("no probe")
	}
	if _, ok = b.allow(); ok {
		t.Fatal("multiple probes")
	}
	b.record(old, true)
	if b.st != stateHalfOpen {
		t.Fatal("stale success completed probe")
	}
	b.record(probe, true)
	if _, ok = b.allow(); !ok {
		t.Fatal("successful probe did not close")
	}
}

func BenchmarkCircuitBreakerConcurrent(b *testing.B) {
	fn := Server(Options{})(func(context.Context, any) (any, error) { return nil, nil })
	_, _ = fn(context.Background(), nil)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := fn(context.Background(), nil); err != nil {
				b.Fatal(err)
			}
		}
	})
}
