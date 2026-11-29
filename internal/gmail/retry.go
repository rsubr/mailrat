package gmail

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strconv"
	"sync"
	"time"

	"google.golang.org/api/googleapi"
)

const (
	// Gmail allows ~250 quota units/s per user; messages.get costs 5.
	requestsPerSecond = 40
	requestBurst      = 40

	maxAttempts = 6
	maxBackoff  = 30 * time.Second
)

// baseBackoff is the first retry delay; a var so tests can shrink it.
var baseBackoff = 500 * time.Millisecond

// pauseGate is a shared pause: once any worker is told to back off, every
// worker waits until the pause ends. The zero value is ready to use.
type pauseGate struct {
	mu    sync.Mutex
	until time.Time
}

func (g *pauseGate) extend(until time.Time) {
	g.mu.Lock()
	if until.After(g.until) {
		g.until = until
	}
	g.mu.Unlock()
}

func (g *pauseGate) wait(ctx context.Context) error {
	for {
		g.mu.Lock()
		d := time.Until(g.until)
		g.mu.Unlock()
		if d <= 0 {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
}

// limiter is a token bucket. A zero rate means unlimited.
type limiter struct {
	rate, burst float64
	mu          sync.Mutex
	tokens      float64
	last        time.Time
}

// wait takes n tokens, sleeping until they are available.
func (l *limiter) wait(ctx context.Context, n int) error {
	if l.rate <= 0 {
		return nil
	}
	l.mu.Lock()
	now := time.Now()
	if l.last.IsZero() {
		l.tokens = l.burst
	} else {
		l.tokens = min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rate)
	}
	l.last = now
	l.tokens -= float64(n)
	var d time.Duration
	if l.tokens < 0 {
		d = time.Duration(-l.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// throttledTransport applies the shared pause and rate limit to every request.
type throttledTransport struct {
	base http.RoundTripper
	c    *Client
}

func (t *throttledTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.c.pause.wait(r.Context()); err != nil {
		return nil, err
	}
	if err := t.c.lim.wait(r.Context(), 1); err != nil {
		return nil, err
	}
	return t.base.RoundTrip(r)
}

// retryable reports whether err is worth retrying and any server-requested delay.
func retryable(err error) (bool, time.Duration) {
	var ge *googleapi.Error
	if !errors.As(err, &ge) {
		return false, 0
	}
	retry := ge.Code == http.StatusTooManyRequests || ge.Code == http.StatusRequestTimeout || ge.Code >= 500
	if ge.Code == http.StatusForbidden {
		for _, e := range ge.Errors {
			if e.Reason == "rateLimitExceeded" || e.Reason == "userRateLimitExceeded" {
				retry = true
			}
		}
	}
	return retry, parseRetryAfter(ge.Header.Get("Retry-After"))
}

// parseRetryAfter accepts delta-seconds or an HTTP date; 0 when absent or invalid.
func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if s, err := strconv.Atoi(v); err == nil && s > 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return 0
}

// backoff returns the delay before retry number attempt (0-based): exponential
// with jitter, never shorter than the server's Retry-After.
func backoff(attempt int, retryAfter time.Duration) time.Duration {
	d := min(maxBackoff, baseBackoff<<min(attempt, 10))
	d = d/2 + rand.N(d/2+1)
	return max(d, retryAfter)
}

// withRetry calls fn, retrying retryable Gmail errors. Each backoff pauses g,
// so concurrent workers wait together instead of retrying in lockstep.
func withRetry[T any](ctx context.Context, g *pauseGate, fn func() (T, error)) (T, error) {
	var zero T
	for attempt := range maxAttempts {
		if err := g.wait(ctx); err != nil {
			return zero, err
		}
		result, err := fn()
		if err == nil {
			return result, nil
		}
		ok, after := retryable(err)
		if !ok {
			return zero, err
		}
		if attempt == maxAttempts-1 {
			return zero, fmt.Errorf("max retries exceeded: %w", err)
		}
		g.extend(time.Now().Add(backoff(attempt, after)))
	}
	return zero, nil // unreachable
}
