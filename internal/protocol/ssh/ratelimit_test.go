package ssh

import (
	"bytes"
	"context"
	"io"
	"testing"
	"time"
)

func TestRateLimiter_NilLimiter_NeverWaits(t *testing.T) {
	var limiter *rateLimiter
	start := time.Now()
	if err := limiter.wait(context.Background(), 1<<30); err != nil {
		t.Fatalf("wait: %v", err)
	}
	if time.Since(start) > 50*time.Millisecond {
		t.Fatal("a nil limiter must not wait")
	}
}

func TestCancelableReader_WithRateLimit_PacesTheStream(t *testing.T) {
	ctx := WithRateLimit(context.Background(), 100<<10) // 100 KiB/s
	reader := cancelableReader{ctx: ctx, reader: bytes.NewReader(make([]byte, 50<<10)), limit: limiterFrom(ctx)}
	start := time.Now()
	if _, err := io.Copy(io.Discard, reader); err != nil {
		t.Fatalf("copy: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 400*time.Millisecond {
		t.Fatalf("50 KiB at 100 KiB/s took %v, want about 500ms", elapsed)
	}
}

func TestRateLimiter_ContextCancelled_StopsWaiting(t *testing.T) {
	ctx, cancel := context.WithCancel(WithRateLimit(context.Background(), 1))
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	err := limiterFrom(ctx).wait(ctx, 1<<20)
	if err == nil {
		t.Fatal("wait must return the context error once cancelled")
	}
}

func TestWithRateLimit_ZeroOrNegative_LeavesContextUnlimited(t *testing.T) {
	if limiterFrom(WithRateLimit(context.Background(), 0)) != nil {
		t.Fatal("zero must mean unlimited")
	}
}
