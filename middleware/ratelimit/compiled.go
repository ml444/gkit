package ratelimit

import (
	"context"
	"fmt"
	"github.com/ml444/gkit/middleware"
	"github.com/ml444/gkit/transport"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

type compiledRule struct {
	cfg         LimitCfg
	expression  *regexp.Regexp
	id          string
	frequencies []Frequency
}

// NewFrequencyLimit validates and snapshots rules before accepting requests.
// Legacy constructors keep their signatures and panic on configuration errors.
func NewFrequencyLimit(cfgs []*LimitCfg, opts ...Option) (middleware.Middleware, error) {
	for _, opt := range opts {
		if opt == nil {
			return nil, fmt.Errorf("ratelimit: nil option")
		}
	}
	o := applyOptions(opts)
	isolated := o.RuleIDs != nil
	if isolated && len(o.RuleIDs) != len(cfgs) {
		return nil, fmt.Errorf("ratelimit: one ID per rule is required")
	}
	seen := map[string]bool{}
	rules := make([]compiledRule, 0, len(cfgs))
	snapshots := make([]*LimitCfg, 0, len(cfgs))
	for i, cfg := range cfgs {
		if cfg == nil {
			return nil, fmt.Errorf("ratelimit: nil rule %d", i)
		}
		rule := compiledRule{cfg: *cfg}
		rule.cfg.Paths = append([]string(nil), cfg.Paths...)
		rule.cfg.Freqs = nil
		if isolated {
			rule.id = o.RuleIDs[i]
			if strings.TrimSpace(rule.id) == "" || seen[rule.id] {
				return nil, fmt.Errorf("ratelimit: rule IDs must be nonempty and unique")
			}
			seen[rule.id] = true
		}
		switch cfg.Kind {
		case MatchKindAll, MatchKindExact:
		case MatchKindRegular:
			expression, err := regexp.Compile(cfg.Pattern)
			if err != nil || cfg.Pattern == "" {
				return nil, fmt.Errorf("ratelimit: invalid pattern %q", cfg.Pattern)
			}
			rule.expression = expression
		default:
			return nil, fmt.Errorf("ratelimit: invalid match kind %d", cfg.Kind)
		}
		merged := map[time.Duration]uint64{}
		for _, f := range cfg.Freqs {
			if f == nil || f.Period < 0 {
				return nil, fmt.Errorf("ratelimit: invalid frequency")
			}
			if f.Period == 0 || f.Limit == 0 {
				continue
			}
			if f.Period.Milliseconds() == 0 {
				return nil, fmt.Errorf("ratelimit: periods must be at least 1ms")
			}
			if isolated {
				period := time.Duration(f.Period.Milliseconds()) * time.Millisecond
				if n, ok := merged[period]; !ok || f.Limit < n {
					merged[period] = f.Limit
				}
			} else {
				rule.frequencies = append(rule.frequencies, *f)
			}
		}
		if isolated {
			for period, limit := range merged {
				rule.frequencies = append(rule.frequencies, Frequency{period, limit})
			}
			sort.Slice(rule.frequencies, func(i, j int) bool { return rule.frequencies[i].Period < rule.frequencies[j].Period })
		}
		for _, f := range rule.frequencies {
			f := f
			rule.cfg.Freqs = append(rule.cfg.Freqs, &f)
		}
		rules = append(rules, rule)
		snapshot := rule.cfg
		snapshots = append(snapshots, &snapshot)
	}
	if o.Store == nil && !isolated {
		return FrequencyLimitWithOptions(snapshots, func(dst *Options) { *dst = o }), nil
	}
	store := o.Store
	if store == nil {
		// Like the legacy route limiter, these windows have no maintenance goroutine.
		// Route templates bound cardinality; inject a managed Store for arbitrary keys.
		store = &MemoryStore{windows: make(map[string]*memWindow)}
	}
	service := o.ServiceName
	if service == "" {
		service = "default"
	}
	return func(next middleware.ServiceHandler) middleware.ServiceHandler {
		return func(ctx context.Context, req any) (any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			tr, ok := transport.FromContext(ctx)
			if !ok {
				if o.FailOpen {
					return next(ctx, req)
				}
				return nil, ErrLimitExceed
			}
			for _, rule := range rules {
				matched := rule.cfg.Kind == MatchKindAll
				if rule.expression != nil {
					matched = rule.expression.MatchString(tr.Path())
				}
				if rule.cfg.Kind == MatchKindExact {
					for _, p := range rule.cfg.Paths {
						if p == tr.Path() {
							matched = true
							break
						}
					}
				}
				if !matched {
					continue
				}
				for _, f := range rule.frequencies {
					key := RateLimitKey(service, tr.Path(), f.Period)
					if isolated {
						path := tr.Path()
						if rule.cfg.Kind == MatchKindAll {
							path = "*"
						}
						key = "gkit:rl:v2:" + url.QueryEscape(service) + ":" + url.QueryEscape(rule.id) + ":" + itoa(f.Period.Milliseconds()) + ":" + url.QueryEscape(path)
					}
					allowed, err := store.Allow(ctx, key, f.Period, f.Limit)
					if err != nil {
						if o.FailOpen {
							continue
						}
						return nil, err
					}
					if !allowed {
						return nil, ErrLimitExceed
					}
				}
			}
			return next(ctx, req)
		}
	}, nil
}
