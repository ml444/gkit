package circuitbreaker

import (
	"context"
	"sync"
	"time"

	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/middleware"
	"github.com/ml444/gkit/pkg/containerx/lru"
	"github.com/ml444/gkit/transport"
)

var ErrOpen = errorx.CreateError(503, 50301, "CIRCUIT: breaker open")

type state int

const (
	stateClosed state = iota
	stateOpen
	stateHalfOpen
)

type breaker struct {
	mu           sync.Mutex
	st           state
	failures     int
	threshold    int
	openDuration time.Duration
	openedAt     time.Time
	generation   uint64
}

func newBreaker(threshold int, open time.Duration) *breaker {
	return &breaker{threshold: threshold, openDuration: open, st: stateClosed}
}

func (b *breaker) allow() (uint64, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.st {
	case stateOpen:
		if time.Since(b.openedAt) < b.openDuration {
			return b.generation, false
		}
		b.st = stateHalfOpen
		b.generation++
		return b.generation, true
	case stateHalfOpen:
		return b.generation, false
	default:
		return b.generation, true
	}
}
func (b *breaker) record(generation uint64, success bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if generation != b.generation {
		return
	}
	if success {
		b.failures = 0
		b.st = stateClosed
		return
	}
	b.failures++
	if b.st == stateHalfOpen || b.failures >= b.threshold {
		b.st = stateOpen
		b.openedAt = time.Now()
		b.generation++
	}
}

// Options configures circuit breaker middleware.
type Options struct {
	Threshold    int
	OpenDuration time.Duration
	MaxBreakers  int // 新增：允许的最大断路器数量
}

// Server returns per-path circuit breaker middleware.
func Server(opt Options) middleware.Middleware {
	if opt.Threshold <= 0 {
		opt.Threshold = 5
	}
	if opt.OpenDuration <= 0 {
		opt.OpenDuration = 30 * time.Second
	}
	if opt.MaxBreakers <= 0 {
		opt.MaxBreakers = 5000 // 默认最多保留 5000 个路由规则
	}
	cache := lru.NewLRUCache[string, *breaker](opt.MaxBreakers)
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req interface{}) (interface{}, error) {
			key := "default"
			if tr, ok := transport.FromContext(ctx); ok {
				key = tr.Path()
			}
			b, ok := cache.Get(key)
			if !ok {
				b, _ = cache.LoadOrStore(key, newBreaker(opt.Threshold, opt.OpenDuration))
			}
			generation, allowed := b.allow()
			if !allowed {
				return nil, ErrOpen
			}
			rsp, err := next(ctx, req)
			b.record(generation, err == nil)
			return rsp, err
		}
	}
}
