package timeout

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPanicUsesCallingRecovery(t *testing.T) {
	defer func() {
		if recover() != "handler panic" {
			t.Error("panic was not transferred to caller")
		}
	}()
	_, _ = Server(time.Second)(func(context.Context, any) (any, error) { panic("handler panic") })(context.Background(), nil)
}
func TestLatePanicIsContainedAndContextServerWaits(t *testing.T) {
	release := make(chan struct{})
	done := make(chan struct{})
	_, err := Server(time.Millisecond)(func(context.Context, any) (any, error) { defer close(done); <-release; panic("late") })(context.Background(), nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(release)
	<-done
	_, err = ContextServer(time.Millisecond)(func(ctx context.Context, _ any) (any, error) { <-ctx.Done(); return nil, ctx.Err() })(context.Background(), nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
