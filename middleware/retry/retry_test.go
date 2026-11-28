package retry

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCancellationStopsBackoffAndCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	fn := Client(Options{Backoff: time.Hour, RetryIf: func(error) bool { return true }}, func(context.Context, any) (any, error) { calls++; cancel(); return nil, errors.New("transient") })
	if _, err := fn(ctx, nil); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	if _, err := fn(ctx, nil); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("called after cancellation")
	}
}
