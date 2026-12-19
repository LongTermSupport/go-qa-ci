package toolstore

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

// What the external tests need of the download retry; nothing here is part of the package.
var (
	ErrTransient     = errTransient
	HTTPOnce         = httpOnce
	DownloadAttempts = downloadAttempts
	DownloadClient   = downloadClient
)

// RetryAfterOf is the wait a transient failure carries from the server's Retry-After, or zero.
func RetryAfterOf(err error) time.Duration {
	if ra, ok := errors.AsType[*retryAfterError](err); ok {
		return ra.after
	}
	return 0
}

// TransientAfter is a transient failure whose server asked for a wait of after.
func TransientAfter(after time.Duration) error {
	return fmt.Errorf("%w: %w", errTransient, &retryAfterError{after: after, err: errors.New("busy")})
}

// WaitFor is the pause before the next attempt, as the retry loop computes it.
func WaitFor(n int, err error) time.Duration { return waitFor(n, err) }

// MaxRetryAfter is the cap on a server's Retry-After.
const MaxRetryAfter = maxRetryAfter

// NoRetryDelay makes the retries immediate for the test.
func NoRetryDelay(tb testing.TB) {
	tb.Helper()
	old := retryDelay
	retryDelay = func(int) time.Duration { return 0 }
	tb.Cleanup(func() { retryDelay = old })
}
