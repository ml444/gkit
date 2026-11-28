package gzip_test

import (
	gz "github.com/ml444/gkit/middleware/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func reviewRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				w.WriteHeader(500)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func TestPanicDiscardsBufferedResponse(t *testing.T) {
	h := reviewRecover(gz.HTTPMiddleware(gz.Options{MinLength: 1024})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "partial secret")
		panic("boom")
	})))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 || w.Body.Len() != 0 {
		t.Fatalf("panic flushed body: status=%d body=%q", w.Code, w.Body.String())
	}
}

func TestUndeclaredTrailerPrefix(t *testing.T) {
	h := gz.HTTPMiddleware(gz.Options{MinLength: 1024})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "small")
		w.Header().Set(http.TrailerPrefix+"X-Checksum", "done")
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if got := w.Result().Trailer.Get("X-Checksum"); got != "done" {
		t.Fatalf("trailer=%q", got)
	}
}
func TestRegressionPanicStatus(t *testing.T) {
	h := reviewRecover(gz.HTTPMiddleware(gz.Options{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("panic response status=%d, want 500", w.Code)
	}
}
func TestRegressionSmallResponseTrailer(t *testing.T) {
	h := gz.HTTPMiddleware(gz.Options{MinLength: 100})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Trailer", "X-Checksum")
		w.WriteHeader(200)
		io.WriteString(w, "small")
		w.Header().Set("X-Checksum", "done")
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	res := w.Result()
	if res.Trailer.Get("X-Checksum") != "done" {
		t.Fatalf("trailer lost: header=%v trailer=%v", res.Header, res.Trailer)
	}
}
