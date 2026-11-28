package httpx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/transport/httpx/coder"
	"github.com/ml444/gkit/transport/httpx/coder/form"
)

// responseWriteError marks a failure after the response status was committed.
// Callers must not try to encode a second HTTP response.
type responseWriteError struct{ err error }

func (e *responseWriteError) Error() string { return "httpx: response write: " + e.err.Error() }
func (e *responseWriteError) Unwrap() error { return e.err }

const maxRespBytes = 10 << 20 // Default response decode limit: 10 MiB.

// Limit speculative allocation for untrusted Content-Length values. This does
// not limit body size; the server's MaxBytesReader still enforces that limit.
const maxRequestBodyPrealloc = 1 << 20

// RequestDecoder is decode request func.
type RequestDecoder func(*http.Request, interface{}) error

// ResponseEncoder is encode response func.
type ResponseEncoder func(int, http.ResponseWriter, *http.Request, interface{}) error

// ErrorEncoder is encode error func.
type ErrorEncoder func(http.ResponseWriter, *http.Request, error)

type IRouterCoder interface {
	BindVars() RequestDecoder
	BindQuery() RequestDecoder
	BindForm() RequestDecoder
	BindBody() RequestDecoder
	ResponseEncoder() ResponseEncoder
	ErrorEncoder() ErrorEncoder
}

type routerCoder struct {
	profile           *codecProfile
	negotiation       NegotiationMode
	strictContentType bool
	jsonMode          JSONMode
	bindVars          RequestDecoder
	bindQuery         RequestDecoder
	bindForm          RequestDecoder
	bindBody          RequestDecoder
	respEnc           ResponseEncoder
	errEnc            ErrorEncoder
}

func newRouterCoder() *routerCoder {
	return newRouterCoderWithProfile(nil)
}

func newRouterCoderWithProfile(profile *codecProfile) *routerCoder {
	c := &routerCoder{profile: profile}
	c.bindVars = func(r *http.Request, target interface{}) error {
		vars := requestVars(r)
		if err := c.profile.get(form.Name).Unmarshal([]byte(vars.Encode()), target); err != nil {
			return defaultError(err)
		}
		return nil
	}
	c.bindQuery = func(r *http.Request, v interface{}) error {
		if err := c.profile.get(form.Name).Unmarshal([]byte(r.URL.Query().Encode()), v); err != nil {
			return defaultError(err)
		}
		return nil
	}
	c.bindForm = func(r *http.Request, v interface{}) error {
		if err := r.ParseForm(); err != nil {
			return err
		}
		if err := c.profile.get(form.Name).Unmarshal([]byte(r.Form.Encode()), v); err != nil {
			return defaultError(err)
		}
		return nil
	}
	c.bindBody = func(r *http.Request, v interface{}) error {
		codec, err := c.requestCodec(r)
		if err != nil {
			return err
		}
		data, err := readRequestBody(r.Body, r.ContentLength)

		// reset body.
		r.Body = io.NopCloser(bytes.NewBuffer(data))

		if err != nil {
			var mbe *http.MaxBytesError
			if errors.As(err, &mbe) {
				return errorx.CreateError(http.StatusRequestEntityTooLarge, errorx.ErrCodeInvalidReqSys, err.Error())
			}
			return errorx.BadRequest(err.Error())
		}
		if len(data) == 0 {
			return nil
		}
		if c.strictContentType && r.Header.Get("Content-Type") == "" {
			return errorx.CreateError(415, errorx.ErrCodeInvalidReqSys, "Content-Type required for nonempty body")
		}
		if err = codec.Unmarshal(data, v); err != nil {
			return errorx.BadRequest(fmt.Sprintf("body unmarshal %s", err.Error()))
		}
		return nil
	}
	c.respEnc = func(status int, w http.ResponseWriter, r *http.Request, v interface{}) error {
		if v == nil {
			w.WriteHeader(status)
			return nil
		}
		if rd, ok := v.(IRedirect); ok {
			redirectUrl, code := rd.Redirect()
			http.Redirect(w, r, redirectUrl, code)
			return nil
		}
		codec, media, err := c.responseCodec(r, w.Header())
		if err != nil {
			return err
		}
		data, err := codec.Marshal(v)
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", media)
		w.WriteHeader(status)
		n, err := w.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		if err != nil {
			return &responseWriteError{err: err}
		}
		return nil
	}
	c.errEnc = func(w http.ResponseWriter, r *http.Request, err error) {
		ex := errorx.FromError(err)
		ex.ConvertMsgByLang(getAcceptLanguage(r)...)
		codec, media, selectErr := c.responseCodec(r, w.Header())
		if selectErr != nil {
			w.WriteHeader(errorx.Status(selectErr))
			return
		}
		body, err := codec.Marshal(ex)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", media)
		w.WriteHeader(int(ex.Status))
		_, _ = w.Write(body)
	}
	return c
}

func readRequestBody(body io.Reader, contentLength int64) ([]byte, error) {
	// ReadAll's initial buffer already accommodates small bodies. Avoid adding
	// speculative capacity for those or for bodies with an unknown length.
	if contentLength < bytes.MinRead {
		return io.ReadAll(body)
	}
	hint := min(contentLength, int64(maxRequestBodyPrealloc))
	// ReadFrom reserves MinRead before each read, including the final EOF read.
	// Leave that space so an exact Content-Length does not trigger growth.
	buf := bytes.NewBuffer(make([]byte, 0, int(hint)+bytes.MinRead))
	_, err := buf.ReadFrom(body)
	return buf.Bytes(), err
}

func (c *routerCoder) BindVars() RequestDecoder {
	return c.bindVars
}

func (c *routerCoder) BindQuery() RequestDecoder {
	return c.bindQuery
}

func (c *routerCoder) BindForm() RequestDecoder {
	return c.bindForm
}

func (c *routerCoder) BindBody() RequestDecoder {
	return c.bindBody
}

func (c *routerCoder) ResponseEncoder() ResponseEncoder {
	return c.respEnc
}

func (c *routerCoder) ErrorEncoder() ErrorEncoder {
	return c.errEnc
}

func DefaultRequestEncoder(_ context.Context, contentType string, in interface{}) ([]byte, error) {
	name := contentSubtype(contentType)
	body, err := coder.GetCoder(name).Marshal(in)
	if err != nil {
		return nil, err
	}
	return body, err
}

// DefaultResponseDecoder is an HTTP response decoder.
func DefaultResponseDecoder(_ context.Context, rsp *http.Response, v interface{}) error {
	return decodeResponse(rsp, v, maxRespBytes, coderByContentType)
}

func decodeResponse(rsp *http.Response, v interface{}, limit int64, lookup func(string) coder.ICoder) error {
	if rsp.StatusCode < 400 && (v == nil || rsp.StatusCode == http.StatusNoContent || rsp.StatusCode == http.StatusResetContent || (rsp.Request != nil && rsp.Request.Method == http.MethodHead)) {
		return nil
	}
	data, err := readResponseBytes(rsp, limit)
	if err != nil {
		return err
	}
	if rsp.StatusCode >= 400 {
		e := new(errorx.Error)
		if err = lookup(rsp.Header.Get("Content-Type")).Unmarshal(data, e); err == nil {
			e.Status = int32(rsp.StatusCode)
			return e
		} else {
			e.Status = int32(rsp.StatusCode)
			e.Code = errorx.ErrCodeInvalidReqSys
			e.Message = string(data)
			return e
		}
	}
	return lookup(rsp.Header.Get("Content-Type")).Unmarshal(data, v)
}

func getCoderForRequest(r *http.Request, name string) (coder.ICoder, bool) {
	return getCoderForRequestWithLookup(r, name, coder.GetCoder)
}

func getCoderForRequestWithLookup(r *http.Request, name string, lookup func(string) coder.ICoder) (coder.ICoder, bool) {
	for _, accept := range r.Header[name] {
		codec := lookup(contentSubtype(accept))
		if codec != nil {
			return codec, true
		}
	}
	return lookup("json"), false
}

func coderByContentType(contentType string) coder.ICoder {
	codec := coder.GetCoder(contentSubtype(contentType))
	if codec != nil {
		return codec
	}
	return coder.GetCoder("json")
}

func contentSubtype(contentType string) string {
	left := strings.Index(contentType, "/")
	if left == -1 {
		return ""
	}
	right := strings.Index(contentType, ";")
	if right == -1 {
		right = len(contentType)
	}
	if right < left {
		return ""
	}
	return contentType[left+1 : right]
}

const contentTypePrefix = "application"

func joinContentType(subtype string) string {
	return strings.Join([]string{contentTypePrefix, subtype}, "/")
}

func defaultError(err error) error {
	return errorx.CreateError(errorx.DefaultStatusCode, errorx.ErrCodeInvalidReqSys, err.Error())
}

func getAcceptLanguage(r *http.Request) (langs []string) {
	for _, lang := range r.Header["Accept-Language"] {
		right := strings.Index(lang, ";")
		if right == -1 {
			right = len(lang)
		}
		l := strings.TrimSpace(lang[:right])
		if l == "" || l == "*" {
			continue
		}
		langs = append(langs, l)
	}
	return
}
