package httpx

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type reviewWireCodec struct{}

func (reviewWireCodec) Name() string                { return "review-wire" }
func (reviewWireCodec) Marshal(any) ([]byte, error) { return []byte("wire"), nil }
func (reviewWireCodec) Unmarshal(b []byte, v any) error {
	if string(b) != "wire" {
		return errors.New("wire expected")
	}
	*(v.(*string)) = "decoded"
	return nil
}
func TestRegressionExplicitRequestMediaMapping(t *testing.T) {
	rc, _ := NewRouterCoder(WithMediaType("application/vnd.review", reviewWireCodec{}))
	r := httptest.NewRequest("POST", "/", strings.NewReader("wire"))
	r.Header.Set("Content-Type", "application/vnd.review")
	var out string
	if err := rc.BindBody()(r, &out); err != nil {
		t.Fatalf("explicit mapping ignored: %v", err)
	}
	if out != "decoded" {
		t.Fatal(out)
	}
}
func TestRegressionExplicitResponseMediaMapping(t *testing.T) {
	decode, _ := NewResponseDecoder(WithDecodeMediaType("application/vnd.review", reviewWireCodec{}))
	r := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/vnd.review"}}, Body: io.NopCloser(strings.NewReader("wire"))}
	var out string
	if err := decode(context.Background(), r, &out); err != nil {
		t.Fatalf("explicit mapping ignored: %v", err)
	}
	if out != "decoded" {
		t.Fatal(out)
	}
}

func TestExplicitMediaMappingLegacyResponse(t *testing.T) {
	rc, err := NewRouterCoder(WithMediaType("application/vnd.review", reviewWireCodec{}))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept", "application/vnd.review")
	w := httptest.NewRecorder()
	if err = rc.ResponseEncoder()(200, w, r, "value"); err != nil {
		t.Fatal(err)
	}
	if w.Body.String() != "wire" || w.Header().Get("Content-Type") != "application/vnd.review" {
		t.Fatalf("%v %s", w.Header(), w.Body.String())
	}
}
