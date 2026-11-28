package ratelimit

import (
	"context"
	"github.com/ml444/gkit/transport"
	"github.com/ml444/gkit/transport/httpx"
	"testing"
	"time"
)

func routeContext(path string) context.Context {
	tr := &httpx.Transport{}
	tr.SetPath(path)
	return transport.ToContext(context.Background(), tr)
}
func TestRuleIsolationAndGlobalBudget(t *testing.T) {
	cfg := []*LimitCfg{{Kind: MatchKindAll, Freqs: []*Frequency{{Period: time.Hour, Limit: 2}, {Period: time.Hour, Limit: 3}}}, {Kind: MatchKindRegular, Pattern: "^/", Freqs: []*Frequency{{Period: time.Hour, Limit: 9}}}}
	mw, err := NewFrequencyLimit(cfg, WithRuleIsolation("global", "routes"), WithFailClosed())
	if err != nil {
		t.Fatal(err)
	}
	fn := mw(func(context.Context, any) (any, error) { return nil, nil })
	for i, path := range []string{"/a", "/b", "/c"} {
		_, err := fn(routeContext(path), nil)
		if (err != nil) != (i == 2) {
			t.Fatalf("%s: %v", path, err)
		}
	}
	if _, err := NewFrequencyLimit(cfg, WithRuleIsolation("duplicate", "duplicate")); err == nil {
		t.Fatal("duplicate IDs")
	}
}
