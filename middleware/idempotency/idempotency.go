// Package idempotency provides duplicate rejection within a bounded TTL.
// It does not cache responses or guarantee exactly-once execution after TTL expiry.
package idempotency

import (
	"context"
	"errors"
	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/internal/responsewriter"
	"github.com/ml444/gkit/log"
	"github.com/ml444/gkit/middleware"
	"net/http"
	"reflect"
	"strconv"
	"time"
)

var ErrDuplicate = errorx.CreateError(409, 40901, "IDEMPOTENCY: duplicate request")

const headerKey = "Idempotency-Key"

type Store interface {
	Reserve(context.Context, string, time.Duration) (bool, error)
	Release(context.Context, string) error
}

// TokenStore releases a reservation only if its ownership token still matches.
// Distributed implementations must compare-and-delete atomically.
type TokenStore interface {
	ReserveWithToken(context.Context, string, time.Duration) (string, bool, error)
	ReleaseWithToken(context.Context, string, string) error
}
type Options struct {
	KeyFunc          func(*http.Request) string
	Scope            string
	ReleaseOnFailure bool
}
type Option func(*Options) error

func WithKeyFunc(fn func(*http.Request) string) Option {
	return func(o *Options) error {
		if fn == nil {
			return errors.New("idempotency: nil key function")
		}
		o.KeyFunc = fn
		return nil
	}
}
func WithScope(scope string) Option { return func(o *Options) error { o.Scope = scope; return nil } }

// WithReleaseOnFailure enables retry after HTTP 5xx or a service error/panic.
func WithReleaseOnFailure(enabled bool) Option {
	return func(o *Options) error { o.ReleaseOnFailure = enabled; return nil }
}
func options(release bool, opts []Option) (Options, error) {
	o := Options{KeyFunc: func(r *http.Request) string { return r.Header.Get(headerKey) }, ReleaseOnFailure: release}
	for _, opt := range opts {
		if opt == nil {
			return o, errors.New("idempotency: nil option")
		}
		if err := opt(&o); err != nil {
			return o, err
		}
	}
	return o, nil
}
func scoped(scope, key string) string {
	if scope == "" || key == "" {
		return key
	}
	return strconv.Itoa(len(scope)) + ":" + scope + ":" + key
}
func reserve(ctx context.Context, s Store, key string, ttl time.Duration) (bool, func(), error) {
	if ts, ok := s.(TokenStore); ok {
		token, allowed, err := ts.ReserveWithToken(ctx, key, ttl)
		return allowed, func() {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			if err := ts.ReleaseWithToken(cleanup, key, token); err != nil {
				log.Errorf("idempotency: release failed: %v", err)
			}
		}, err
	}
	allowed, err := s.Reserve(ctx, key, ttl)
	return allowed, func() {
		if err := s.Release(ctx, key); err != nil {
			log.Errorf("idempotency: release failed: %v", err)
		}
	}, err
}
func configuredStore(store Store, release bool) (Store, error) {
	if store == nil {
		store = NewMemoryStore()
	}
	value := reflect.ValueOf(store)
	if value.Kind() == reflect.Ptr && value.IsNil() {
		return nil, errors.New("idempotency: typed nil store")
	}
	if release {
		if _, ok := store.(TokenStore); !ok {
			return nil, errors.New("idempotency: failure release requires TokenStore; disable release or implement ownership tokens")
		}
	}
	return store, nil
}

// NewHTTPMiddleware validates options. Default: raw key, 24h TTL, no failure release.
func NewHTTPMiddleware(store Store, ttl time.Duration, opts ...Option) (middleware.HttpMiddleware, error) {
	o, err := options(false, opts)
	if err != nil {
		return nil, err
	}
	store, err = configuredStore(store, o.ReleaseOnFailure)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return httpMiddleware(store, ttl, o), nil
}
func httpMiddleware(store Store, ttl time.Duration, o Options) middleware.HttpMiddleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := scoped(o.Scope, o.KeyFunc(r))
			if key == "" {
				next.ServeHTTP(w, r)
				return
			}
			allowed, release, err := reserve(r.Context(), store, key, ttl)
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			if !allowed {
				http.Error(w, ErrDuplicate.Error(), 409)
				return
			}
			if !o.ReleaseOnFailure {
				next.ServeHTTP(w, r)
				return
			}
			sw := &statusCapture{ResponseWriter: w}
			completed := false
			defer func() {
				if !completed || sw.status >= 500 {
					release()
				}
			}()
			next.ServeHTTP(responsewriter.Preserve(sw, w), r)
			completed = true
		})
	}
}
func HTTPMiddleware(store Store, ttl time.Duration) middleware.HttpMiddleware {
	mw, err := NewHTTPMiddleware(store, ttl)
	if err != nil {
		panic(err)
	}
	return mw
}

// NewServer defaults to failure release and therefore requires TokenStore.
func NewServer(store Store, ttl time.Duration, key func(context.Context) string, opts ...Option) (middleware.Middleware, error) {
	o, err := options(true, opts)
	if err != nil {
		return nil, err
	}
	store, err = configuredStore(store, o.ReleaseOnFailure)
	if err != nil {
		return nil, err
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return serviceMiddleware(store, ttl, key, o), nil
}
func serviceMiddleware(store Store, ttl time.Duration, keyFunc func(context.Context) string, o Options) middleware.Middleware {
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req any) (rsp any, err error) {
			key := ""
			if keyFunc != nil {
				key = scoped(o.Scope, keyFunc(ctx))
			}
			if key == "" {
				return next(ctx, req)
			}
			allowed, release, err := reserve(ctx, store, key, ttl)
			if err != nil {
				return nil, err
			}
			if !allowed {
				return nil, ErrDuplicate
			}
			completed := false
			defer func() {
				if o.ReleaseOnFailure && (!completed || err != nil) {
					release()
				}
			}()
			rsp, err = next(ctx, req)
			completed = true
			if err != nil {
				return nil, err
			}
			return rsp, nil
		}
	}
}

// Server retains legacy Store support. Prefer NewServer to validate safe release.
func Server(store Store, ttl time.Duration, key func(context.Context) string) middleware.Middleware {
	if store == nil {
		store = NewMemoryStore()
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	o, _ := options(true, nil)
	return serviceMiddleware(store, ttl, key, o)
}

type statusCapture struct {
	http.ResponseWriter
	status int
}

func (w *statusCapture) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusCapture) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	if code >= 200 || code == 101 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}
func (w *statusCapture) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return w.ResponseWriter.Write(b)
}
func (w *statusCapture) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
