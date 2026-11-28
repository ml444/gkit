package metrics

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/ml444/gkit/pkg/header"
)

func TestHTTPMiddlewareObserveDurationWithTrace(t *testing.T) {
	rec := NewInMemoryRecorder()
	SetRecorder(rec)

	h := HTTPMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	ctx := header.WithTraceID(req.Context(), "4bf92f3577b34da6a3ce929d0e0e4736")
	ctx = header.WithSpanID(ctx, "00f067aa0ba902b7")
	req = req.WithContext(ctx)

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	if len(rec.Durations) != 1 {
		t.Fatalf("durations = %d, want 1", len(rec.Durations))
	}
}

func TestStatusAndRecorderIsolation(t *testing.T) {
	rec := NewInMemoryRecorder()
	other := NewInMemoryRecorder()
	SetRecorder(other)
	for _, code := range []int{0, 201} {
		h := HTTPMiddlewareWithRecorder(rec)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if code != 0 {
				w.WriteHeader(code)
				w.WriteHeader(500)
			}
		}))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/random/id", nil))
	}
	if rec.Requests["GET __unmatched__ OK"] != 1 || rec.Requests["GET __unmatched__ Created"] != 1 || len(other.Requests) != 0 {
		t.Fatalf("metrics %v global %v", rec.Requests, other.Requests)
	}
}
func TestConcurrentRecorderReplacementAndFlush(t *testing.T) {
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := NewInMemoryRecorder()
			SetRecorder(rec)
			HTTPMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.(http.Flusher).Flush() })).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
		}()
	}
	wg.Wait()
}

func BenchmarkMetricsRequest(b *testing.B) {
	h := HTTPMiddlewareWithRecorder(nopRecorder{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	r := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	for range b.N {
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}

func BenchmarkMetricsConcurrent(b *testing.B) {
	h := HTTPMiddlewareWithRecorder(nopRecorder{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	r := httptest.NewRequest("GET", "/", nil)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
	})
}
