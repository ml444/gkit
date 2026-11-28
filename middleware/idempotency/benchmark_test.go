package idempotency

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestExpiryIndexRemainsBoundedAfterRelease(t *testing.T) {
	s := NewMemoryStore()
	for i := 0; i < 2000; i++ {
		key := fmt.Sprint(i)
		token, ok, err := s.ReserveWithToken(context.Background(), key, time.Hour)
		if !ok || err != nil {
			t.Fatal(err)
		}
		_ = s.ReleaseWithToken(context.Background(), key, token)
	}
	if len(s.keys) != 0 || len(s.expires) != 0 {
		t.Fatal("released reservations retained in index")
	}
}
func BenchmarkReservation(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("legacy-scan-%d", n), func(b *testing.B) {
			keys := make(map[string]time.Time, n)
			expires := time.Now().Add(time.Hour)
			for i := 0; i < n; i++ {
				keys[fmt.Sprint(i)] = expires
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				now := time.Now()
				for k, exp := range keys {
					if now.After(exp) {
						delete(keys, k)
					}
				}
				if !now.Before(keys["0"]) {
					b.Fatal("expired")
				}
			}
		})
		b.Run(fmt.Sprintf("indexed-%d", n), func(b *testing.B) {
			s := NewMemoryStore()
			for i := 0; i < n; i++ {
				_, _ = s.Reserve(context.Background(), fmt.Sprint(i), time.Hour)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				ok, err := s.Reserve(context.Background(), "0", time.Hour)
				if ok || err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
