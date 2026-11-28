package gzip

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/ml444/gkit/internal/responsewriter"
	"github.com/ml444/gkit/log"
	"github.com/ml444/gkit/middleware"
)

type Options struct {
	MinLength int
	Level     int
}
type gzipResponseWriter struct {
	frozen http.Header
	http.ResponseWriter
	pool              *sync.Pool
	gz                *gzip.Writer
	minLength, status int
	buf               []byte
	committed         bool
	bodyAllowed       bool
	err               error
}

func (w *gzipResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *gzipResponseWriter) WriteHeader(code int) {
	if w.committed || w.status != 0 {
		return
	}
	if code < 100 || code > 999 {
		panic(fmt.Sprintf("invalid WriteHeader code %d", code))
	}
	if code < 200 {
		w.ResponseWriter.WriteHeader(code)
		if code == 101 {
			w.committed = true
			w.bodyAllowed = true
		}
		return
	}
	w.status = code
	w.frozen = w.Header().Clone()
}
func (w *gzipResponseWriter) commit(forceIdentity bool) error {
	if w.committed {
		return w.err
	}
	w.committed = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	h := w.Header()
	trailers := make(http.Header)
	if w.frozen != nil {
		for _, line := range w.frozen.Values("Trailer") {
			for _, name := range strings.Split(line, ",") {
				name = http.CanonicalHeaderKey(strings.TrimSpace(name))
				if name != "" {
					trailers[name] = append([]string(nil), h.Values(name)...)
				}
			}
		}
		for name, values := range h {
			if strings.HasPrefix(name, http.TrailerPrefix) {
				trailers[name] = append([]string(nil), values...)
			}
		}
		clear(h)
		for key, values := range w.frozen {
			h[key] = values
		}
		w.frozen = nil
	}
	w.bodyAllowed = w.status != 204 && w.status != 205 && w.status != 304
	compress := !forceIdentity && w.bodyAllowed && len(w.buf) >= w.minLength && h.Get("Content-Encoding") == "" && h.Get("Content-Range") == "" && !strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") && !strings.Contains(strings.ToLower(h.Get("Cache-Control")), "no-transform")
	if compress {
		if _, ok := h["Content-Type"]; !ok {
			h.Set("Content-Type", http.DetectContentType(w.buf))
		}
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		w.gz = w.pool.Get().(*gzip.Writer)
		w.gz.Reset(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(w.status)
	// Trailer values belong to the live header map after final headers have
	// been submitted. They are allowed to change after logical WriteHeader.
	for name, values := range trailers {
		if values == nil {
			h.Del(name)
		} else {
			h[name] = values
		}
	}
	if len(w.buf) > 0 && w.bodyAllowed {
		var dst io.Writer = w.ResponseWriter
		if w.gz != nil {
			dst = w.gz
		}
		n, err := dst.Write(w.buf)
		w.err = err
		if n != len(w.buf) && w.err == nil {
			w.err = io.ErrShortWrite
		}
	}
	w.buf = nil
	return w.err
}
func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if w.status == 204 || w.status == 205 || w.status == 304 {
		return 0, http.ErrBodyNotAllowed
	}
	if !w.committed {
		if w.status == 0 {
			w.WriteHeader(200)
		}
		w.buf = append(w.buf, b...)
		if len(w.buf) >= w.minLength {
			if err := w.commit(false); err != nil {
				return 0, err
			}
		}
		return len(b), nil
	}
	if !w.bodyAllowed {
		return 0, http.ErrBodyNotAllowed
	}
	if w.gz != nil {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}
func (w *gzipResponseWriter) FlushError() error {
	if err := w.commit(len(w.buf) < w.minLength); err != nil {
		return err
	}
	if w.gz != nil {
		if err := w.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}
func (w *gzipResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if len(w.buf) > 0 || w.gz != nil {
		if err := w.FlushError(); err != nil {
			return nil, nil, err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Hijack()
}
func (w *gzipResponseWriter) Close() error {
	err := w.commit(false)
	if w.gz != nil {
		closeErr := w.gz.Close()
		w.gz.Reset(io.Discard)
		w.pool.Put(w.gz)
		w.gz = nil
		if err == nil {
			err = closeErr
		}
	}
	return err
}

func (w *gzipResponseWriter) abort() {
	w.buf = nil
	if w.gz != nil {
		w.gz.Reset(io.Discard)
		w.pool.Put(w.gz)
		w.gz = nil
	}
}
func acceptsGzip(h http.Header) bool {
	wildcard := -1.0
	for _, line := range h.Values("Accept-Encoding") {
		for _, part := range strings.Split(line, ",") {
			coding, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil {
				continue
			}
			q := 1.0
			if value, ok := params["q"]; ok {
				q, err = strconv.ParseFloat(value, 64)
				if err != nil || q < 0 || q > 1 || q != q {
					q = 0
				}
			}
			if strings.EqualFold(coding, "gzip") {
				return q > 0
			}
			if coding == "*" {
				wildcard = q
			}
		}
	}
	return wildcard > 0
}
func varyEncoding(h http.Header) {
	for _, line := range h.Values("Vary") {
		for _, v := range strings.Split(line, ",") {
			if strings.EqualFold(strings.TrimSpace(v), "Accept-Encoding") || strings.TrimSpace(v) == "*" {
				return
			}
		}
	}
	h.Add("Vary", "Accept-Encoding")
}

// NewHTTPMiddleware validates compression configuration without panicking.
func NewHTTPMiddleware(opt Options) (middleware.HttpMiddleware, error) {
	if opt.MinLength <= 0 {
		opt.MinLength = 1024
	}
	if opt.Level == 0 {
		opt.Level = gzip.DefaultCompression
	}
	if _, err := gzip.NewWriterLevel(io.Discard, opt.Level); err != nil {
		return nil, fmt.Errorf("gzip: %w", err)
	}
	pool := &sync.Pool{New: func() any { w, _ := gzip.NewWriterLevel(io.Discard, opt.Level); return w }}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead || r.Header.Get("Upgrade") != "" {
				next.ServeHTTP(w, r)
				return
			}
			varyEncoding(w.Header())
			if !acceptsGzip(r.Header) {
				next.ServeHTTP(w, r)
				return
			}
			gw := &gzipResponseWriter{ResponseWriter: w, pool: pool, minLength: opt.MinLength}
			completed := false
			defer func() {
				if !completed {
					gw.abort()
					return
				}
				if err := gw.Close(); err != nil {
					log.Errorf("gzip: response write: %v", err)
				}
			}()
			next.ServeHTTP(responsewriter.Preserve(gw, w), r)
			completed = true
		})
	}, nil
}

// HTTPMiddleware preserves the original API; invalid options panic at construction.
func HTTPMiddleware(opt Options) middleware.HttpMiddleware {
	mw, err := NewHTTPMiddleware(opt)
	if err != nil {
		panic(err)
	}
	return mw
}
