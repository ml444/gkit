package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"

	"github.com/ml444/gkit/errorx"
	"github.com/ml444/gkit/transport/httpx/coder"
)

// ResponseTooLargeError retains the remote status and the configured byte limit.
// Unwrap preserves the legacy errorx 502/50201 classification.
type ResponseTooLargeError struct {
	Limit      int64
	StatusCode int
}

func (*ResponseTooLargeError) Error() string { return "httpx: response body too large" }
func (*ResponseTooLargeError) Unwrap() error {
	return errorx.CreateError(502, 50201, "response body too large")
}

type responseDecodeConfig struct {
	limit             int64
	profile           *codecProfile
	strictContentType bool
}

type ResponseDecoderOption func(*responseDecodeConfig) error

// NewResponseDecoder snapshots codec configuration. The default limit is 10 MiB.
// Use the result with WithResponseDecoder. It does not affect raw Do responses.
func NewResponseDecoder(opts ...ResponseDecoderOption) (DecodeResponseFunc, error) {
	c := responseDecodeConfig{limit: maxRespBytes, profile: defaultCodecProfile()}
	for _, opt := range opts {
		if opt == nil {
			return nil, errors.New("httpx: nil response decoder option")
		}
		if err := opt(&c); err != nil {
			return nil, err
		}
	}
	return func(_ context.Context, r *http.Response, out interface{}) error {
		skip := r.StatusCode < 400 && (out == nil || r.StatusCode == 204 || r.StatusCode == 205 || (r.Request != nil && r.Request.Method == http.MethodHead))
		if c.strictContentType && !skip {
			values := r.Header.Values("Content-Type")
			media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			_, ok := c.profile.mediaCodec(media, params)
			if len(values) != 1 || err != nil || !ok {
				return &ResponseContentTypeError{StatusCode: r.StatusCode, ContentType: r.Header.Get("Content-Type")}
			}
		}
		return decodeResponse(r, out, c.limit, func(value string) coder.ICoder {
			if codec, _, ok := c.profile.lookupMedia(value); ok {
				return codec
			}
			return c.profile.get(contentSubtype(value))
		})
	}, nil
}

// WithDecodeMaxBytes limits bytes consumed by decoding, including error bodies.
// Zero is unlimited; negative values are invalid. Skipped success bodies are not read.
func WithDecodeMaxBytes(n int64) ResponseDecoderOption {
	return func(c *responseDecodeConfig) error {
		if n < 0 {
			return errors.New("httpx: decode limit must not be negative")
		}
		c.limit = n
		return nil
	}
}

// WithDecodeJSONCoder replaces JSON decoding and JSON fallback for this decoder.
func WithDecodeJSONCoder(codec coder.ICoder) ResponseDecoderOption {
	return func(c *responseDecodeConfig) error {
		if isNilCoderOptionValue(codec) || codec.Name() != "json" {
			return errors.New("httpx: JSON codec must be non-nil and named json")
		}
		c.profile.codecs["json"] = codec
		for i := range c.profile.media {
			if c.profile.media[i].media == "application/json" {
				c.profile.media[i].codec = codec
			}
		}
		return nil
	}
}

func readResponseBytes(r *http.Response, limit int64) ([]byte, error) {
	var reader io.Reader = r.Body
	if limit > 0 {
		n := limit
		if n < math.MaxInt64 {
			n++
		}
		reader = io.LimitReader(reader, n)
	}
	data, err := io.ReadAll(reader)
	if limit > 0 && int64(len(data)) > limit {
		return nil, &ResponseTooLargeError{Limit: limit, StatusCode: r.StatusCode}
	}
	return data, err
}

// ResponseContentTypeError preserves the remote status when strict decoding rejects a representation.
type ResponseContentTypeError struct {
	StatusCode  int
	ContentType string
}

func (e *ResponseContentTypeError) Error() string {
	return fmt.Sprintf("httpx: unsupported response Content-Type %q (status %d)", e.ContentType, e.StatusCode)
}
func (e *ResponseContentTypeError) Unwrap() error { return errorx.CreateError(502, 50202, e.Error()) }
func WithDecodeStrictContentType(enabled bool) ResponseDecoderOption {
	return func(c *responseDecodeConfig) error { c.strictContentType = enabled; return nil }
}
func WithDecodeMediaType(media string, codec coder.ICoder) ResponseDecoderOption {
	return func(c *responseDecodeConfig) error { return registerMedia(c.profile, media, codec) }
}
