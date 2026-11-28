package timeout

import (
	"context"
	"github.com/ml444/gkit/log"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/ml444/gkit/middleware"
)

// HTTPMiddleware applies a per-request context timeout.
func HTTPMiddleware(d time.Duration) middleware.HttpMiddleware {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, d, "Request Timeout")
	}
}

// Server returns at the deadline. The handler must honor context cancellation:
// Go cannot terminate an arbitrary handler that ignores it.
func Server(d time.Duration) middleware.Middleware {
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req any) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, d)
			defer cancel()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			type result struct {
				value any
				err   error
				pan   any
				stack []byte
			}
			ch := make(chan result)
			abandoned := make(chan struct{})
			defer close(abandoned)
			go func() {
				r := result{}
				defer func() {
					if p := recover(); p != nil {
						r.pan = p
						r.stack = debug.Stack()
					}
					select {
					case ch <- r:
					case <-abandoned:
						if r.pan != nil {
							log.Errorf("timeout: handler panic after caller returned: %v\n%s", r.pan, r.stack)
						}
					}
				}()
				r.value, r.err = next(ctx, req)
			}()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case r := <-ch:
				if r.pan != nil {
					panic(r.pan)
				}
				return r.value, r.err
			}
		}
	}
}

// ContextServer synchronously calls the handler with a deadline and returns its
// result. Unlike Server, it waits for a handler that ignores cancellation.
func ContextServer(d time.Duration) middleware.Middleware {
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req any) (any, error) {
			ctx, cancel := context.WithTimeout(ctx, d)
			defer cancel()
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return next(ctx, req)
		}
	}
}
