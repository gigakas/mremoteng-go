package ssh

import (
	"context"
	"sync"
	"time"
)

type rateKey struct{}

// WithRateLimit returns a context that caps the transfers started under it to
// bytesPerSecond, shared by every file of the same transfer. A value of zero or
// less leaves the context unlimited.
func WithRateLimit(ctx context.Context, bytesPerSecond int64) context.Context {
	if bytesPerSecond <= 0 {
		return ctx
	}
	return context.WithValue(ctx, rateKey{}, &rateLimiter{rate: float64(bytesPerSecond)})
}

// limiterFrom returns the limiter carried by ctx, or nil when unlimited.
func limiterFrom(ctx context.Context) *rateLimiter {
	limiter, _ := ctx.Value(rateKey{}).(*rateLimiter)
	return limiter
}

// rateLimiter paces a byte stream by scheduling when each chunk may be
// considered sent. It keeps no burst, so the average cannot exceed the rate.
type rateLimiter struct {
	rate float64

	mu   sync.Mutex
	next time.Time
}

// wait blocks long enough that n bytes respect the rate, or until ctx ends. A
// nil limiter never waits.
func (l *rateLimiter) wait(ctx context.Context, n int) error {
	if l == nil || n <= 0 {
		return nil
	}
	l.mu.Lock()
	now := time.Now()
	if l.next.Before(now) {
		l.next = now
	}
	l.next = l.next.Add(time.Duration(float64(n) / l.rate * float64(time.Second)))
	delay := l.next.Sub(now)
	l.mu.Unlock()

	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
