package metrics

import (
	"context"
	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/internal/responsewriter"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ml444/gkit/middleware"
	"github.com/ml444/gkit/pkg/header"
	"github.com/ml444/gkit/transport"
	"github.com/ml444/gkit/transport/httpx"
)

// Recorder records request metrics.
type Recorder interface {
	IncRequests(method, path string, status int)
	ObserveDuration(method, path string, duration time.Duration)
	ObserveDurationWithTrace(method, path string, duration time.Duration, trace header.TraceInfo)
}

type nopRecorder struct{}

func (nopRecorder) IncRequests(string, string, int)               {}
func (nopRecorder) ObserveDuration(string, string, time.Duration) {}
func (nopRecorder) ObserveDurationWithTrace(string, string, time.Duration, header.TraceInfo) {
}

type recorderHolder struct{ recorder Recorder }

var defaultRecorder atomic.Pointer[recorderHolder]

func currentRecorder() Recorder {
	if h := defaultRecorder.Load(); h != nil {
		return h.recorder
	}
	return nopRecorder{}
}

// SetRecorder publishes a recorder safely. Each request uses one snapshot.
func SetRecorder(r Recorder) {
	if r != nil {
		defaultRecorder.Store(&recorderHolder{r})
	}
}
func HTTPMiddleware() middleware.HttpMiddleware { return httpMiddleware(currentRecorder) }

// HTTPMiddlewareWithRecorder isolates metrics from the process-global recorder.
func HTTPMiddlewareWithRecorder(r Recorder) middleware.HttpMiddleware {
	if r == nil {
		r = nopRecorder{}
	}
	return httpMiddleware(func() Recorder { return r })
}
func httpMiddleware(recorder func() Recorder) middleware.HttpMiddleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rec := recorder()
			start := time.Now()
			sw := &statusCapture{ResponseWriter: w}
			completed := false
			defer func() {
				code := sw.status
				if code == 0 {
					code = 200
					if !completed {
						code = 500
					}
				}
				path := httpx.RoutePattern(r)
				if path == "" {
					path = "__unmatched__"
				}
				rec.IncRequests(r.Method, path, code)
				rec.ObserveDurationWithTrace(r.Method, path, time.Since(start), header.TraceInfoFromRequest(r))
			}()
			next.ServeHTTP(responsewriter.Preserve(sw, w), r)
			completed = true
		})
	}
}
func Server() middleware.Middleware { return serviceMiddleware(currentRecorder) }
func ServerWithRecorder(r Recorder) middleware.Middleware {
	if r == nil {
		r = nopRecorder{}
	}
	return serviceMiddleware(func() Recorder { return r })
}
func serviceMiddleware(recorder func() Recorder) middleware.Middleware {
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req any) (any, error) {
			rec := recorder()
			start := time.Now()
			path := "unknown"
			if tr, ok := transport.FromContext(ctx); ok {
				path = tr.Path()
			}
			rsp, err := next(ctx, req)
			rec.IncRequests("RPC", path, errorx.Status(err))
			rec.ObserveDurationWithTrace("RPC", path, time.Since(start), header.TraceInfoFromContext(ctx))
			return rsp, err
		}
	}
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
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}
func (w *statusCapture) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// InMemoryRecorder is a simple thread-safe recorder for tests.
type InMemoryRecorder struct {
	mu        sync.Mutex
	Requests  map[string]int
	Durations []time.Duration
}

func NewInMemoryRecorder() *InMemoryRecorder {
	return &InMemoryRecorder{Requests: make(map[string]int)}
}

func (r *InMemoryRecorder) IncRequests(method, path string, status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := method + " " + path + " " + http.StatusText(status)
	r.Requests[key]++
}

func (r *InMemoryRecorder) ObserveDuration(method, path string, d time.Duration) {
	r.ObserveDurationWithTrace(method, path, d, header.TraceInfo{})
}

func (r *InMemoryRecorder) ObserveDurationWithTrace(method, path string, d time.Duration, _ header.TraceInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Durations = append(r.Durations, d)
}
