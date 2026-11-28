package httpx

import (
	"errors"
	"github.com/ml444/gkit/errorx"
	jsoncodec "github.com/ml444/gkit/transport/httpx/coder/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type negotiationPayload struct{ Name string }

func TestNegotiationPolicy(t *testing.T) {
	for _, tc := range []struct {
		accept, media string
		status        int
	}{{"application/json;q=0, */*;q=1", "application/xml", 200}, {"application/xml;q=0.2, application/json;q=0.8", "application/json", 200}, {"application/json;q=0, */*;q=0", "", 406}, {"application/json;q=2", "", 400}, {"application/unregistered", "", 406}, {"application/json,", "application/json", 200}, {"", "", 406}} {
		rc, err := NewRouterCoder(WithNegotiation(NegotiationStrict))
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept", tc.accept)
		w := httptest.NewRecorder()
		err = rc.ResponseEncoder()(200, w, r, negotiationPayload{"value"})
		if err != nil {
			rc.ErrorEncoder()(w, r, err)
		}
		if w.Code != tc.status || w.Header().Get("Content-Type") != tc.media {
			t.Fatalf("%s: %d %v %v", tc.accept, w.Code, w.Header(), err)
		}
		if tc.status != 200 && w.Body.Len() != 0 {
			t.Fatal("negotiation failure must have empty body")
		}
	}
	codec := jsoncodec.NewCoder(jsoncodec.DefaultOptions())
	rc, err := NewRouterCoder(WithNegotiation(NegotiationStrict), WithMediaType(`application/example; note="a,b"`, codec))
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Accept", `application/example; note="a,b"`)
	w := httptest.NewRecorder()
	if err = rc.ResponseEncoder()(200, w, r, map[string]int{"value": 1}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(w.Header().Get("Content-Type"), "application/example") {
		t.Fatal(w.Header())
	}
}
func TestStrictRequestTypeAndLegacyFallback(t *testing.T) {
	strict, _ := NewRouterCoder(WithStrictContentType(true))
	for _, tc := range []struct {
		content, body string
		want          int
	}{{"", "{}", 415}, {"text/plain", "{}", 415}, {"not a type", "{}", 400}, {"application/json; charset=utf-8", "{}", 200}, {"", "", 200}, {"text/plain", "", 415}} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
		if tc.content != "" {
			r.Header.Set("Content-Type", tc.content)
		}
		var target map[string]any
		err := strict.BindBody()(r, &target)
		if errorx.Status(err) != tc.want {
			t.Fatalf("%s %q: %v", tc.content, tc.body, err)
		}
	}
	legacy, _ := NewRouterCoder()
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"a":1}`))
	r.Header.Set("Content-Type", "text/plain")
	var target map[string]int
	if err := legacy.BindBody()(r, &target); err != nil || target["a"] != 1 {
		t.Fatal(err)
	}
}
func TestStrictResponseContentTypePreservesRemoteStatus(t *testing.T) {
	decode, _ := NewResponseDecoder(WithDecodeStrictContentType(true))
	var out map[string]any
	response := &http.Response{StatusCode: 503, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("down"))}
	err := decode(nil, response, &out)
	var typed *ResponseContentTypeError
	if !errors.As(err, &typed) || typed.StatusCode != 503 {
		t.Fatal(err)
	}
	response.StatusCode = 204
	response.Header = nil
	if err = decode(nil, response, &out); err != nil {
		t.Fatal(err)
	}
}
