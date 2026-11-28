package idempotency

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTokenOwnershipAndCapacity(t *testing.T) {
	ctx := context.Background()
	s, _ := NewMemoryStoreWithCapacity(1)
	old, ok, err := s.ReserveWithToken(ctx, "a", -time.Second)
	if err != nil || !ok {
		t.Fatal(err)
	}
	current, ok, err := s.ReserveWithToken(ctx, "a", time.Hour)
	if err != nil || !ok || old == current {
		t.Fatal("new ownership required")
	}
	if err = s.ReleaseWithToken(ctx, "a", old); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ = s.ReserveWithToken(ctx, "a", time.Hour); ok {
		t.Fatal("old owner released new reservation")
	}
	if _, _, err = s.ReserveWithToken(ctx, "b", time.Hour); !errors.Is(err, ErrCapacity) {
		t.Fatal(err)
	}
	_ = s.ReleaseWithToken(ctx, "a", current)
	if _, ok, err = s.ReserveWithToken(ctx, "b", time.Hour); err != nil || !ok {
		t.Fatal(err)
	}
}

type legacyStore struct{}

func (legacyStore) Reserve(context.Context, string, time.Duration) (bool, error) { return true, nil }
func (legacyStore) Release(context.Context, string) error                        { return nil }
func TestFailureReleaseAndValidation(t *testing.T) {
	if _, err := NewServer(legacyStore{}, time.Hour, nil); err == nil {
		t.Fatal("unsafe release accepted")
	}
	if _, err := NewServer(legacyStore{}, time.Hour, nil, WithReleaseOnFailure(false)); err != nil {
		t.Fatal(err)
	}
	store := NewMemoryStore()
	calls := 0
	mw, err := NewHTTPMiddleware(store, time.Hour, WithScope("tenant"), WithReleaseOnFailure(true))
	if err != nil {
		t.Fatal(err)
	}
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(503)
		} else {
			w.WriteHeader(200)
		}
	}))
	for _, want := range []int{503, 200, 409} {
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set(headerKey, "a")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("status %d want %d", w.Code, want)
		}
	}
}
func TestServiceErrorReleasesWithCancelledContext(t *testing.T) {
	store := NewMemoryStore()
	ctx, cancel := context.WithCancel(context.Background())
	mw, _ := NewServer(store, time.Hour, func(context.Context) string { return "key" })
	_, err := mw(func(context.Context, any) (any, error) { cancel(); return nil, errors.New("business") })(ctx, nil)
	if err == nil {
		t.Fatal("error lost")
	}
	if ok, err := store.Reserve(context.Background(), "key", time.Hour); err != nil || !ok {
		t.Fatal("cancelled owner did not release")
	}
}
