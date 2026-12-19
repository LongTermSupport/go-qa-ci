package toolstore

import (
	"testing"
	"time"
)

// What the external tests need of the download retry; nothing here is part of the package.
var (
	ErrTransient     = errTransient
	HTTPOnce         = httpOnce
	DownloadAttempts = downloadAttempts
)

// NoRetryDelay makes the retries immediate for the test.
func NoRetryDelay(tb testing.TB) {
	tb.Helper()
	old := retryDelay
	retryDelay = func(int) time.Duration { return 0 }
	tb.Cleanup(func() { retryDelay = old })
}
