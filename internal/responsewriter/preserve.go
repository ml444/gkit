// Package responsewriter preserves optional HTTP interfaces around middleware writers.
package responsewriter

import (
	"bufio"
	"net"
	"net/http"
)

type base struct{ http.ResponseWriter }

func (b base) Unwrap() http.ResponseWriter { return b.ResponseWriter }

type flushWriter struct {
	base
	flush func() error
}

func (w flushWriter) Flush()            { _ = w.flush() }
func (w flushWriter) FlushError() error { return w.flush() }

type hijackWriter struct {
	base
	hijack func() (net.Conn, *bufio.ReadWriter, error)
}

func (w hijackWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }

type bothWriter struct {
	flushWriter
	hijack func() (net.Conn, *bufio.ReadWriter, error)
}

func (w bothWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.hijack() }

// Preserve exposes Flusher and Hijacker only when the original writer supports them.
// The wrapper can implement FlushError/Hijack to finish its own buffered output.
func Preserve(w, original http.ResponseWriter) http.ResponseWriter {
	b := base{w}
	_, f := original.(http.Flusher)
	h, hasH := original.(http.Hijacker)
	flush := func() error {
		if x, ok := w.(interface{ FlushError() error }); ok {
			return x.FlushError()
		}
		return http.NewResponseController(original).Flush()
	}
	hijack := func() (net.Conn, *bufio.ReadWriter, error) {
		if x, ok := w.(http.Hijacker); ok {
			return x.Hijack()
		}
		return h.Hijack()
	}
	switch {
	case f && hasH:
		return bothWriter{flushWriter{b, flush}, hijack}
	case f:
		return flushWriter{b, flush}
	case hasH:
		return hijackWriter{b, hijack}
	default:
		return b
	}
}
