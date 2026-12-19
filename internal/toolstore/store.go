package toolstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/LongTermSupport/go-qa-ci/internal/launch"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// DirEnv names the one environment variable that moves the tool directory.
const DirEnv = "GOQA_TOOLS_DIR"

const (
	// attemptTimeout bounds one download attempt, so a stalled transfer is retried, not waited out.
	attemptTimeout = 5 * time.Minute
	// downloadAttempts is how many times a transient failure is tried before giving up.
	downloadAttempts = 4
	dirMode          = 0o750
	// DefaultMaxArchiveBytes bounds a release download: the pinned archives are tens of megabytes,
	// so 256 MiB leaves room to grow while a wrong or hostile URL cannot fill memory.
	DefaultMaxArchiveBytes = 256 << 20
)

// Store is the directory the pinned tools are installed into. Dir/<name>/<version>/<name> is a
// release tool; a Go tool's version directory also names the Go that built it
// (<version>+<goversion>, made path-safe), so a toolchain change reinstalls it. The Download, GoInstall and
// GoVersion fields are the seams the tests replace.
type Store struct {
	// Dir holds the tools; it must be absolute.
	Dir string
	// Lock is the pin set.
	Lock Lock
	// Log receives one line for each tool installed.
	Log io.Writer
	// Download writes the body of the https URL to w.
	Download func(ctx context.Context, url string, w io.Writer) error
	// GoInstall runs `go install pkg` (package@version) with GOBIN set to gobin.
	GoInstall func(ctx context.Context, pkg, gobin string) error
	// GoVersion is the version of the go command that builds the Go tools.
	GoVersion func() (string, error)
	// Platform is "GOOS/GOARCH"; release archives exist for ReleasePlatforms only.
	Platform string
	// MaxArchiveBytes caps a release download; zero means DefaultMaxArchiveBytes.
	MaxArchiveBytes int64
}

// New is a Store that uses the network and the go command.
func New(lock Lock, dir string, log io.Writer) *Store {
	return &Store{
		Dir:       dir,
		Lock:      lock,
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
		Log:       log,
		Download:  httpDownload,
		GoInstall: goInstall,
		GoVersion: goVersion(),
	}
}

// DefaultDir is the tool directory: $GOQA_TOOLS_DIR, else <user cache dir>/go-qa/tools.
func DefaultDir() (string, error) {
	if dir := os.Getenv(DirEnv); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("%s=%q must be an absolute path", DirEnv, dir)
		}
		return dir, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("no cache directory for the pinned tools (set %s): %w", DirEnv, err)
	}
	return filepath.Join(cache, "go-qa", "tools"), nil
}

// dir is where the tool is installed; its directory names the platform, so one cache directory
// shared by an amd64 and an arm64 machine never serves one the other's binary, and a Go tool's
// also names the Go that builds it.
func (s *Store) dir(tool Tool) (string, error) {
	key := tool.Version + "+" + strings.ReplaceAll(s.Platform, "/", "-")
	if tool.Kind == KindGo {
		goVersion, err := s.GoVersion()
		if err != nil {
			return "", fmt.Errorf("the go version that builds %s: %w", tool.Name, err)
		}
		key += "+" + goVersion
	}
	return filepath.Join(s.Dir, tool.Name, pathSafe(key)), nil
}

// pathSafe makes a version key one directory name that is also a usable PATH entry: anything but
// letters, digits and ._+- (a go version can carry ':' and spaces, as go1.26.10-X:nodwarf5 does)
// becomes '_'.
func pathSafe(key string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("._+-", r):
			return r
		default:
			return '_'
		}
	}, key)
}

// Resolve is the path of the installed pinned copy of name.
func (s *Store) Resolve(name string) (string, bool) {
	tool, err := s.Lock.Tool(name)
	if err != nil {
		return "", false
	}
	dir, err := s.dir(tool)
	if err != nil {
		return "", false
	}
	path := filepath.Join(dir, name)
	info, statErr := os.Stat(path)
	if statErr != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return path, true
}

// Missing lists the pinned tools that are not installed, sorted.
func (s *Store) Missing() []string {
	var missing []string
	for _, name := range s.Lock.Names() {
		if _, ok := s.Resolve(name); !ok {
			missing = append(missing, name)
		}
	}
	return missing
}

// Install installs the named tools (every pinned tool when none are named) that are not installed.
func (s *Store) Install(ctx context.Context, names ...string) error {
	if len(names) == 0 {
		names = s.Lock.Names()
	}
	tools := make([]Tool, 0, len(names))
	for _, name := range names {
		tool, err := s.Lock.Tool(name)
		if err != nil {
			return err
		}
		tools = append(tools, tool)
	}
	for _, tool := range tools {
		if _, ok := s.Resolve(tool.Name); ok {
			continue
		}
		if err := s.install(ctx, tool); err != nil {
			return fmt.Errorf("installing %s %s: %w", tool.Name, tool.Version, err)
		}
		if _, err := fmt.Fprintf(s.Log, "installed %s %s\n", tool.Name, tool.Version); err != nil {
			return fmt.Errorf("writing the install log: %w", err)
		}
	}
	return nil
}

// Ensure installs what is missing, then puts the directory of every named pinned tool first on
// PATH, so the pinned copy answers for the name and a copy elsewhere on PATH never does.
func (s *Store) Ensure(ctx context.Context, names ...string) error {
	if err := s.Install(ctx, names...); err != nil {
		return err
	}
	if len(names) == 0 {
		names = s.Lock.Names()
	}
	dirs := make([]string, 0, len(names)+1)
	for _, name := range names {
		path, ok := s.Resolve(name)
		if !ok {
			return fmt.Errorf("%s is not installed after installing it", name)
		}
		dir := filepath.Dir(path)
		if strings.ContainsRune(dir, os.PathListSeparator) {
			return fmt.Errorf("%s is installed in %s, which holds the PATH list separator %q and so cannot be put on PATH; set %s to a directory without it",
				name, dir, os.PathListSeparator, DirEnv)
		}
		dirs = append(dirs, dir)
	}
	dirs = append(dirs, os.Getenv("PATH"))
	if err := os.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator))); err != nil {
		return fmt.Errorf("putting the pinned tools on PATH: %w", err)
	}
	return nil
}

// install builds the tool in a scratch directory beside its final place and renames it in.
func (s *Store) install(ctx context.Context, tool Tool) (err error) {
	if err = s.checkInstallable(tool); err != nil {
		return err
	}
	final, err := s.dir(tool)
	if err != nil {
		return err
	}
	parent := filepath.Join(s.Dir, tool.Name)
	if err = os.MkdirAll(parent, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", parent, err)
	}
	scratch, err := os.MkdirTemp(parent, ".install-")
	if err != nil {
		return fmt.Errorf("creating a scratch directory: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(scratch); removeErr != nil && err == nil {
			err = fmt.Errorf("removing %s: %w", scratch, removeErr)
		}
		if err != nil {
			err = errors.Join(err, removeIfEmpty(parent))
		}
	}()
	stage := filepath.Join(scratch, "stage")
	if err = os.Mkdir(stage, dirMode); err != nil {
		return fmt.Errorf("creating %s: %w", stage, err)
	}
	if tool.Kind == KindGo {
		err = s.buildGo(ctx, tool, stage)
	} else {
		err = s.fetchRelease(ctx, tool, stage)
	}
	if err != nil {
		return err
	}
	if _, statErr := os.Stat(filepath.Join(stage, tool.Name)); statErr != nil {
		return fmt.Errorf("the install produced no %s: %w", tool.Name, statErr)
	}
	if err = os.Rename(stage, final); err != nil {
		if _, ok := s.Resolve(tool.Name); ok {
			return nil // another go-qa installed the same version first
		}
		return fmt.Errorf("placing the tool: %w", err)
	}
	return nil
}

// checkInstallable refuses, before anything is fetched, what cannot be installed verified.
func (s *Store) checkInstallable(tool Tool) error {
	if tool.Kind != KindRelease {
		return nil
	}
	if !slices.Contains(ReleasePlatforms, s.Platform) {
		return fmt.Errorf("release archives are pinned for %s only, not %s", strings.Join(ReleasePlatforms, " and "), s.Platform)
	}
	if _, known := releases[tool.Name]; !known {
		return fmt.Errorf("no archive layout is known for %s", tool.Name)
	}
	if tool.Sum(s.Platform) == "" {
		return fmt.Errorf("%s is a [release] tool, so tools.lock must pin its sha256 for %s (section %s)", tool.Name, s.Platform, checksumSection(s.Platform))
	}
	return nil
}

func (s *Store) buildGo(ctx context.Context, tool Tool, stage string) error {
	if err := s.GoInstall(ctx, tool.Package+"@"+tool.Version, stage); err != nil {
		return fmt.Errorf("go install: %w", err)
	}
	return nil
}

// fetchRelease downloads the archive, verifies it against the pinned sha256 and only then
// extracts the binary.
func (s *Store) fetchRelease(ctx context.Context, tool Tool, stage string) error {
	spec := releases[tool.Name]
	goarch := arch(s.Platform)
	url := spec.url(tool.Version, goarch)
	limit := s.MaxArchiveBytes
	if limit == 0 {
		limit = DefaultMaxArchiveBytes
	}
	var archive bytes.Buffer
	hash := sha256.New()
	err := withRetry(ctx, s.Log, url, func() error {
		// A failed attempt may have written part of the body: start each one empty.
		archive.Reset()
		hash.Reset()
		return s.Download(ctx, url, &cappedWriter{w: io.MultiWriter(&archive, hash), left: limit})
	})
	if err != nil {
		if errors.Is(err, errArchiveTooLarge) {
			return fmt.Errorf("the archive at %s exceeds %d bytes", url, limit)
		}
		return fmt.Errorf("downloading %s: %w", url, err)
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != tool.Sum(s.Platform) {
		return fmt.Errorf("the archive has sha256 %s, tools.lock pins %s", got, tool.Sum(s.Platform))
	}
	return extract(archive.Bytes(), spec.zipped, spec.member(tool.Version, goarch), filepath.Join(stage, tool.Name))
}

func httpDownload(ctx context.Context, url string, w io.Writer) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("refusing the non-https URL %s", url)
	}
	return httpOnce(ctx, http.DefaultClient, url, w)
}

// errTransient marks a failure worth another attempt: the network or the server, not the request.
var errTransient = errors.New("transient")

// retryDelay is the wait before attempt n+1; a variable so the tests can make it zero.
var retryDelay = func(n int) time.Duration { return time.Duration(n) * 2 * time.Second }

// withRetry runs attempt up to downloadAttempts times while it fails with errTransient, stopping
// at once when ctx ends. Any other failure, and success, return immediately.
func withRetry(ctx context.Context, log io.Writer, url string, attempt func() error) error {
	var err error
	for n := 1; n <= downloadAttempts; n++ {
		if err = attempt(); err == nil || !errors.Is(err, errTransient) {
			return err
		}
		if n == downloadAttempts || ctx.Err() != nil {
			break
		}
		if log != nil {
			// A failed log line must not turn a retry into a failure: the download is what matters.
			if _, werr := fmt.Fprintf(log, "retrying %s (attempt %d of %d failed: %v)\n", url, n, downloadAttempts, err); werr != nil {
				return fmt.Errorf("logging a retry: %w", werr)
			}
		}
		select {
		case <-ctx.Done():
			return errors.Join(err, ctx.Err())
		case <-time.After(retryDelay(n)):
		}
	}
	return fmt.Errorf("after %d attempts: %w", downloadAttempts, err)
}

// httpOnce is one attempt to fetch url into w, bounded by attemptTimeout. A network error, a 5xx, a
// 429 and a body cut short are errTransient; a refusal (404, 403), a bad request and a failure of
// w itself are not.
func httpOnce(ctx context.Context, client *http.Client, url string, w io.Writer) (err error) {
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("building the request: %w", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return networkError(parent, fmt.Errorf("fetching: %w", err))
	}
	defer func() { err = errors.Join(err, resp.Body.Close()) }()
	if resp.StatusCode != http.StatusOK {
		failure := fmt.Errorf("server answered %s", resp.Status)
		if resp.StatusCode >= http.StatusInternalServerError || resp.StatusCode == http.StatusTooManyRequests {
			return fmt.Errorf("%w: %w", errTransient, failure)
		}
		return failure
	}
	body := &watchedReader{r: resp.Body}
	if _, err = io.Copy(w, body); err != nil {
		failure := fmt.Errorf("reading the body: %w", err)
		if body.err != nil {
			return networkError(parent, failure)
		}
		return failure
	}
	return nil
}

// networkError is err marked transient unless the caller's own context has ended.
func networkError(parent context.Context, err error) error {
	if parent.Err() != nil {
		return err
	}
	return fmt.Errorf("%w: %w", errTransient, err)
}

// watchedReader remembers a read failure, so a failure of the reader can be told from one of the
// writer it is copied into.
type watchedReader struct {
	r   io.Reader
	err error
}

func (c *watchedReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		c.err = err
	}
	return n, err //nolint:wrapcheck // a pass-through: io.Copy compares against io.EOF itself
}

func goInstall(ctx context.Context, pkg, gobin string) error {
	goBinary, err := launch.Find("go")
	if err != nil {
		return fmt.Errorf("the go command is needed to build %s: %w", pkg, err)
	}
	out, err := runners.CaptureEnv(ctx, "", goInstallEnv(gobin), goBinary, "install", pkg)
	if err != nil {
		return fmt.Errorf("go install: %w", err)
	}
	if out.Code != 0 {
		return fmt.Errorf("go install exited %d: %s", out.Code, strings.TrimSpace(out.Combined()))
	}
	return nil
}

// Names are the pinned tools, sorted.
func (s *Store) Names() []string { return s.Lock.Names() }

// goInstallEnv makes `go install pkg@version` independent of the consumer's module: -mod=vendor
// cannot query a module, and a go.work would add its own requirements. GOTOOLCHAIN and GOPROXY
// stay the consumer's.
func goInstallEnv(gobin string) []string {
	return []string{"GOBIN=" + gobin, "GOFLAGS=-mod=mod", "GOWORK=off"}
}

var errArchiveTooLarge = errors.New("archive too large")

// cappedWriter fails the write that would take the total past the cap, so an oversized download
// stops before it is held in memory.
type cappedWriter struct {
	w    io.Writer
	left int64
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > c.left {
		return 0, errArchiveTooLarge
	}
	c.left -= int64(len(p))
	n, err := c.w.Write(p)
	if err != nil {
		return n, fmt.Errorf("buffering the archive: %w", err)
	}
	return n, nil
}

// removeIfEmpty removes dir after a failed install when nothing else lives in it; a directory
// another install is using is left alone.
func removeIfEmpty(dir string) error {
	err := os.Remove(dir)
	if err == nil || errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTEMPTY) {
		return nil
	}
	return fmt.Errorf("removing %s: %w", dir, err)
}

// goVersion asks the go command that builds the Go tools for its version, once.
func goVersion() func() (string, error) {
	var once sync.Once
	var version string
	var err error
	return func() (string, error) {
		once.Do(func() { version, err = queryGoVersion() })
		return version, err
	}
}

func queryGoVersion() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	goBinary, err := launch.Find("go")
	if err != nil {
		return "", fmt.Errorf("the go command is needed to build the Go tools: %w", err)
	}
	out, err := runners.Capture(ctx, "", goBinary, "env", "GOVERSION")
	if err != nil {
		return "", fmt.Errorf("go env GOVERSION: %w", err)
	}
	version := strings.TrimSpace(out.Stdout)
	if out.Code != 0 || version == "" {
		return "", fmt.Errorf("go env GOVERSION exited %d: %s", out.Code, strings.TrimSpace(out.Combined()))
	}
	return version, nil
}
