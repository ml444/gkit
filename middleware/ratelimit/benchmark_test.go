package ratelimit

import (
	"regexp"
	"testing"
)

func BenchmarkRuleMatching(b *testing.B) {
	cfg := &LimitCfg{Kind: MatchKindRegular, Pattern: "^/api/users/[0-9]+$"}
	re := regexp.MustCompile(cfg.Pattern)
	b.Run("legacy-compile", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if !matchCfg(cfg, "/api/users/123") {
				b.Fatal("match")
			}
		}
	})
	b.Run("compiled", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			if !re.MatchString("/api/users/123") {
				b.Fatal("match")
			}
		}
	})
}
