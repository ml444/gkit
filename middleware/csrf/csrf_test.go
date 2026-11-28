package csrf

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCSRF_SkipsBearerWhenEnabled(t *testing.T) {
	opt := DefaultOptions()
	opt.SkipBearer = true
	h := HTTPMiddleware(opt)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer token-abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for bearer API", rec.Code)
	}
}

func TestCSRF_EnforcesWhenBearerDisabled(t *testing.T) {
	opt := DefaultOptions()
	if opt.SkipBearer {
		t.Fatal("default must protect cookie/session apps")
	}
	h := HTTPMiddleware(opt)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	req.Header.Set("Authorization", "Bearer token-abc")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 when SkipBearer=false", rec.Code)
	}
}
