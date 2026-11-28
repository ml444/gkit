package gzip

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompressionBoundariesAndNegotiation(t *testing.T) {
	for _, tc := range []struct {
		body, accept string
		compressed   bool
	}{{"small", "gzip", false}, {strings.Repeat("x", 64), "gzip", true}, {strings.Repeat("x", 64), "gzip;q=0, *;q=1", false}, {strings.Repeat("x", 64), "br, *;q=0.5", true}} {
		h := HTTPMiddleware(Options{MinLength: 16})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201); _, _ = io.WriteString(w, tc.body) }))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", tc.accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 201 {
			t.Fatal(w.Code)
		}
		body := w.Body.String()
		if (w.Header().Get("Content-Encoding") == "gzip") != tc.compressed {
			t.Fatalf("encoding %v", w.Header())
		}
		if tc.compressed {
			z, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			b, err := io.ReadAll(z)
			if err != nil {
				t.Fatal(err)
			}
			body = string(b)
			_ = z.Close()
		}
		if body != tc.body {
			t.Fatalf("body %q", body)
		}
	}
}
func TestFlushAndBodyless(t *testing.T) {
	for _, status := range []int{200, 204, 304} {
		h := HTTPMiddleware(Options{MinLength: 16})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			if status == 200 {
				_, _ = io.WriteString(w, "small")
				w.(http.Flusher).Flush()
				_, _ = io.WriteString(w, strings.Repeat("x", 32))
			}
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("status %d headers %v", w.Code, w.Header())
		}
		if status != 200 && w.Body.Len() != 0 {
			t.Fatal("body forbidden")
		}
	}
	if _, err := NewHTTPMiddleware(Options{Level: 100}); err == nil {
		t.Fatal("invalid level accepted")
	}
}

type brokenWriter struct{ header http.Header }

func (w brokenWriter) Header() http.Header     { return w.header }
func (brokenWriter) WriteHeader(int)           {}
func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func TestWriteFailurePreserved(t *testing.T) {
	mw, _ := NewHTTPMiddleware(Options{MinLength: 1})
	_ = mw
	w := &gzipResponseWriter{ResponseWriter: brokenWriter{make(http.Header)}, minLength: 100}
	_, _ = w.Write([]byte("x"))
	if err := w.Close(); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal(err)
	}
}

func BenchmarkGzipResponse(b *testing.B) {
	for _, size := range []int{64, 4096} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			body := strings.Repeat("x", size)
			h := HTTPMiddleware(Options{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Accept-Encoding", "gzip")
			b.ReportAllocs()
			for range b.N {
				h.ServeHTTP(httptest.NewRecorder(), r)
			}
		})
	}
}

func TestLogicalHeaderCommit(t *testing.T) {
	h := HTTPMiddleware(Options{MinLength: 100})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Value", "before")
		w.WriteHeader(201)
		w.Header().Set("X-Value", "after")
		_, _ = io.WriteString(w, "small")
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Result().Header.Get("X-Value") != "before" {
		t.Fatal(w.Result().Header)
	}
}

func BenchmarkGzipConcurrent(b *testing.B) {
	body := strings.Repeat("x", 4096)
	h := HTTPMiddleware(Options{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, body) }))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
	})
}
