package toolstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/toolstore"
)

// failFirstDownload makes the fixture's first download write half the archive and then fail as a
// dropped connection does; later downloads serve it whole.
func failFirstDownload(f *fixture) {
	serve := f.store.Download
	calls := 0
	f.store.Download = func(ctx context.Context, url string, w io.Writer) error {
		calls++
		if calls > 1 {
			return serve(ctx, url, w)
		}
		f.downloads = append(f.downloads, url)
		half := f.archives[url][:len(f.archives[url])/2]
		if _, err := w.Write(half); err != nil {
			return fmt.Errorf("writing: %w", err)
		}
		return fmt.Errorf("%w: connection reset", toolstore.ErrTransient)
	}
}

func TestInstallRetriesATransientDownloadFailureAndDiscardsTheHalfArchive(t *testing.T) {
	toolstore.NoRetryDelay(t)
	f := goodFixture(t)
	failFirstDownload(f)
	if err := f.store.Install(t.Context(), "ast-grep"); err != nil {
		t.Fatalf("a download that fails once must succeed on the retry (and the checksum must not see the half archive): %v", err)
	}
	if len(f.downloads) != 2 {
		t.Errorf("downloads: %v, want two attempts", f.downloads)
	}
	if _, ok := f.store.Resolve("ast-grep"); !ok {
		t.Error("the tool is not installed")
	}
}

func TestInstallGivesUpAfterTheAttemptBudgetAndLeavesNothing(t *testing.T) {
	toolstore.NoRetryDelay(t)
	f := goodFixture(t)
	f.store.Download = func(_ context.Context, url string, _ io.Writer) error {
		f.downloads = append(f.downloads, url)
		return fmt.Errorf("%w: connection reset", toolstore.ErrTransient)
	}
	err := f.store.Install(t.Context(), "ast-grep")
	want := fmt.Sprintf("after %d attempts", toolstore.DownloadAttempts)
	if err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "ast-grep") {
		t.Fatalf("want an error naming the tool and %q, got %v", want, err)
	}
	if len(f.downloads) != toolstore.DownloadAttempts {
		t.Errorf("attempts: %d, want %d", len(f.downloads), toolstore.DownloadAttempts)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("left files behind: %v", left)
	}
}

func TestInstallDoesNotRetryAPermanentFailure(t *testing.T) {
	toolstore.NoRetryDelay(t)
	t.Run("an error that is not transient", func(t *testing.T) {
		f := goodFixture(t)
		delete(f.archives, astGrepURL)
		if err := f.store.Install(t.Context(), "ast-grep"); err == nil {
			t.Fatal("want an error")
		}
		if len(f.downloads) != 1 {
			t.Errorf("attempts: %v, want one", f.downloads)
		}
	})
	t.Run("a checksum mismatch", func(t *testing.T) {
		f := newFixture(t, "", sum([]byte("another archive")))
		if err := f.store.Install(t.Context(), "ast-grep"); err == nil {
			t.Fatal("want an error")
		}
		if len(f.downloads) != 1 {
			t.Errorf("attempts: %v, want one", f.downloads)
		}
	})
}

// server answers the first failures requests with status, then serves body.
func server(t *testing.T, failures int32, status int, body []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var calls atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) <= failures {
			http.Error(w, "no", status)
			return
		}
		if _, err := w.Write(body); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &calls
}

func TestHTTPOnceClassifiesTheFailures(t *testing.T) {
	for _, tc := range []struct {
		status    int
		transient bool
	}{
		{http.StatusServiceUnavailable, true},
		{http.StatusBadGateway, true},
		{http.StatusTooManyRequests, true},
		{http.StatusNotFound, false},
		{http.StatusForbidden, false},
	} {
		srv, calls := server(t, 1, tc.status, nil)
		err := toolstore.HTTPOnce(t.Context(), srv.Client(), srv.URL, io.Discard)
		if err == nil || errors.Is(err, toolstore.ErrTransient) != tc.transient {
			t.Errorf("status %d: transient=%v wanted, got %v", tc.status, tc.transient, err)
		}
		if calls.Load() != 1 {
			t.Errorf("status %d: %d requests, want one", tc.status, calls.Load())
		}
	}
}

func TestHTTPOnceTreatsAConnectionDroppedMidBodyAsTransient(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		if _, err := w.Write([]byte("only part")); err != nil {
			t.Error(err)
		}
		panic(http.ErrAbortHandler) // closes the connection before the promised length
	}))
	t.Cleanup(srv.Close)
	var got bytes.Buffer
	err := toolstore.HTTPOnce(t.Context(), srv.Client(), srv.URL, &got)
	if !errors.Is(err, toolstore.ErrTransient) {
		t.Fatalf("a short body must be transient, got %v", err)
	}
}

func TestHTTPOnceDoesNotCallAWriterFailureTransient(t *testing.T) {
	srv, calls := server(t, 0, 0, []byte("a body"))
	err := toolstore.HTTPOnce(t.Context(), srv.Client(), srv.URL, failingWriter{})
	if err == nil || errors.Is(err, toolstore.ErrTransient) {
		t.Fatalf("a failure of our own writer is not the network's: %v", err)
	}
	if calls.Load() != 1 {
		t.Errorf("%d requests, want one", calls.Load())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestInstallThroughARealServerThatFailsOnceThenServes(t *testing.T) {
	toolstore.NoRetryDelay(t)
	f := goodFixture(t)
	srv, calls := server(t, 1, http.StatusServiceUnavailable, f.archives[astGrepURL])
	f.store.Download = func(ctx context.Context, _ string, w io.Writer) error {
		return toolstore.HTTPOnce(ctx, srv.Client(), srv.URL, w)
	}
	if err := f.store.Install(t.Context(), "ast-grep"); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("requests: %d, want 2 (one refused, one served)", got)
	}
}

func TestACancelledInstallStopsRetrying(t *testing.T) {
	f := goodFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	f.store.Download = func(_ context.Context, url string, _ io.Writer) error {
		f.downloads = append(f.downloads, url)
		cancel()
		return fmt.Errorf("%w: connection reset", toolstore.ErrTransient)
	}
	if err := f.store.Install(ctx, "ast-grep"); err == nil {
		t.Fatal("want an error")
	}
	if len(f.downloads) != 1 {
		t.Errorf("attempts after cancel: %v, want one", f.downloads)
	}
}
