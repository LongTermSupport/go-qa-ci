package toolstore_test

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/launch"
	"github.com/LongTermSupport/go-qa-ci/internal/toolstore"
)

const linuxAMD64 = "linux/amd64"

func sum(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func tarGz(t *testing.T, member string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: member, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func zipOf(t *testing.T, member string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(member)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err = zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// fixture is a store over a temporary directory whose downloader serves archives from a map and
// whose go install writes a marker program; calls are counted.
type fixture struct {
	store     *toolstore.Store
	archives  map[string][]byte
	downloads []string
	goInstall []string
	log       bytes.Buffer
}

func lockText(sumGolangci, sumAstGrep string) string {
	return "[go]\ndeadcode = \"golang.org/x/tools/cmd/deadcode@v0.52.0\"\n" +
		"[release]\ngolangci-lint = \"2.14.0\"\nast-grep = \"0.50.0\"\n" +
		"[checksums]\n" + checksumLine("golangci-lint", sumGolangci) + checksumLine("ast-grep", sumAstGrep)
}

func checksumLine(name, value string) string {
	if value == "" {
		return ""
	}
	return name + " = \"" + value + "\"\n"
}

const (
	golangciURL = "https://github.com/golangci/golangci-lint/releases/download/v2.14.0/golangci-lint-2.14.0-linux-amd64.tar.gz"
	astGrepURL  = "https://github.com/ast-grep/ast-grep/releases/download/0.50.0/app-x86_64-unknown-linux-gnu.zip"
)

func newFixture(t *testing.T, golangciSum, astGrepSum string) *fixture {
	t.Helper()
	lock, err := toolstore.ParseLock(lockText(golangciSum, astGrepSum))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{archives: map[string][]byte{
		golangciURL: tarGz(t, "golangci-lint-2.14.0-linux-amd64/golangci-lint", []byte("golangci-binary")),
		astGrepURL:  zipOf(t, "ast-grep", []byte("ast-grep-binary")),
	}}
	f.store = &toolstore.Store{
		Dir:      t.TempDir(),
		Lock:     lock,
		Platform: linuxAMD64,
		Log:      &f.log,
		Download: func(_ context.Context, url string, w io.Writer) error {
			f.downloads = append(f.downloads, url)
			data, ok := f.archives[url]
			if !ok {
				return errors.New("no such url " + url)
			}
			if _, err := w.Write(data); err != nil {
				return fmt.Errorf("serving %s: %w", url, err)
			}
			return nil
		},
		GoVersion: func() (string, error) { return "go1.25.1", nil },
		GoInstall: func(_ context.Context, pkg, gobin string) error {
			f.goInstall = append(f.goInstall, pkg+" -> "+gobin)
			return os.WriteFile(filepath.Join(gobin, "deadcode"), []byte("deadcode-binary"), 0o600)
		},
	}
	return f
}

func goodFixture(t *testing.T) *fixture {
	t.Helper()
	probe := newFixture(t, "", "")
	return newFixture(t, sum(probe.archives[golangciURL]), sum(probe.archives[astGrepURL]))
}

func entries(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestInstallPlacesEveryToolUnderItsVersion(t *testing.T) {
	f := goodFixture(t)
	if err := f.store.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	for name, version := range map[string]string{"golangci-lint": "2.14.0", "ast-grep": "0.50.0", "deadcode": "v0.52.0"} {
		path, ok := f.store.Resolve(name)
		if name == "deadcode" {
			version += "+linux-amd64+go1.25.1" // a Go tool is keyed by the Go that builds it too
		} else {
			version += "+linux-amd64"
		}
		want := filepath.Join(f.store.Dir, name, version, name)
		if !ok || path != want {
			t.Errorf("%s: resolved %q (%v), want %q", name, path, ok, want)
		}
		if info, err := os.Stat(want); err != nil || (name != "deadcode" && info.Mode().Perm()&0o100 == 0) {
			t.Errorf("%s: not an executable file: %v", name, err)
		}
	}
	if got := f.goInstall; len(got) != 1 || !strings.HasPrefix(got[0], "golang.org/x/tools/cmd/deadcode@v0.52.0 -> ") {
		t.Errorf("go install calls: %v", got)
	}
}

func TestInstallRefusesAChecksumMismatchAndLeavesNothing(t *testing.T) {
	f := newFixture(t, sum([]byte("another archive")), "")
	err := f.store.Install(t.Context(), "golangci-lint")
	if err == nil || !strings.Contains(err.Error(), "sha256") || !strings.Contains(err.Error(), "golangci-lint") {
		t.Fatalf("want a sha256 mismatch naming the tool, got %v", err)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("a refused install left files behind: %v", left)
	}
	if _, ok := f.store.Resolve("golangci-lint"); ok {
		t.Error("a refused install resolves")
	}
}

func TestInstallRefusesAReleaseToolWithNoPinnedChecksumBeforeDownloading(t *testing.T) {
	f := newFixture(t, "", "")
	err := f.store.Install(t.Context(), "ast-grep")
	if err == nil || !strings.Contains(err.Error(), "[checksums]") {
		t.Fatalf("want a refusal naming [checksums], got %v", err)
	}
	if len(f.downloads) != 0 {
		t.Errorf("downloaded before refusing: %v", f.downloads)
	}
}

func TestInstallRefusesAnUnpinnedName(t *testing.T) {
	f := goodFixture(t)
	if err := f.store.Install(t.Context(), "nope"); err == nil || !strings.Contains(err.Error(), "nope is not pinned") {
		t.Fatalf("got %v", err)
	}
}

func TestSecondInstallDoesNothing(t *testing.T) {
	f := goodFixture(t)
	if err := f.store.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	downloads, installs := len(f.downloads), len(f.goInstall)
	if err := f.store.Install(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.downloads) != downloads || len(f.goInstall) != installs {
		t.Errorf("second install fetched again: downloads %v, go install %v", f.downloads, f.goInstall)
	}
}

func TestAFailedDownloadLeavesNothingInPlace(t *testing.T) {
	f := goodFixture(t)
	delete(f.archives, astGrepURL)
	if err := f.store.Install(t.Context(), "ast-grep"); err == nil || !strings.Contains(err.Error(), "ast-grep") {
		t.Fatalf("want an error naming the tool, got %v", err)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("left files behind: %v", left)
	}
}

func TestAnArchiveWithoutTheBinaryLeavesNothingInPlace(t *testing.T) {
	probe := goodFixture(t)
	archive := tarGz(t, "golangci-lint-2.14.0-linux-amd64/README", []byte("x"))
	f := newFixture(t, sum(archive), sum(probe.archives[astGrepURL]))
	f.archives[golangciURL] = archive
	err := f.store.Install(t.Context(), "golangci-lint")
	if err == nil || !strings.Contains(err.Error(), "golangci-lint-2.14.0-linux-amd64/golangci-lint") {
		t.Fatalf("want the missing member named, got %v", err)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("left files behind: %v", left)
	}
}

func TestAFailedGoInstallLeavesNothingInPlace(t *testing.T) {
	f := goodFixture(t)
	f.store.GoInstall = func(context.Context, string, string) error { return errors.New("build failed") }
	if err := f.store.Install(t.Context(), "deadcode"); err == nil || !strings.Contains(err.Error(), "build failed") {
		t.Fatalf("got %v", err)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("left files behind: %v", left)
	}
}

func TestAGoInstallThatBuiltNothingIsAnError(t *testing.T) {
	f := goodFixture(t)
	f.store.GoInstall = func(context.Context, string, string) error { return nil }
	if err := f.store.Install(t.Context(), "deadcode"); err == nil {
		t.Fatal("want an error: nothing was built")
	}
}

func TestReleaseToolsNeedLinuxAMD64(t *testing.T) {
	f := goodFixture(t)
	f.store.Platform = "darwin/arm64"
	err := f.store.Install(t.Context(), "golangci-lint")
	if err == nil || !strings.Contains(err.Error(), "darwin/arm64") || !strings.Contains(err.Error(), linuxAMD64) {
		t.Fatalf("want the platform named, got %v", err)
	}
	if len(f.downloads) != 0 {
		t.Errorf("downloaded on an unsupported platform: %v", f.downloads)
	}
}

func TestCheckReportsWhatIsMissing(t *testing.T) {
	f := goodFixture(t)
	if got := f.store.Missing(); strings.Join(got, ",") != "ast-grep,deadcode,golangci-lint" {
		t.Errorf("missing before install: %v", got)
	}
	if err := f.store.Install(t.Context(), "ast-grep"); err != nil {
		t.Fatal(err)
	}
	if got := f.store.Missing(); strings.Join(got, ",") != "deadcode,golangci-lint" {
		t.Errorf("missing after one install: %v", got)
	}
}

func TestEnsureInstallsWhatIsMissingAndPutsThePinnedCopyFirstOnPath(t *testing.T) {
	f := goodFixture(t)
	faketool.Install(t, "ast-grep", faketool.Spec{})
	if err := f.store.Ensure(t.Context(), "ast-grep"); err != nil {
		t.Fatal(err)
	}
	found, err := launch.Find("ast-grep")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(f.store.Dir, "ast-grep", "0.50.0+linux-amd64", "ast-grep"); found != want {
		t.Errorf("a PATH copy answers for the pinned tool: %s, want %s", found, want)
	}
	if len(f.downloads) != 1 {
		t.Errorf("downloads: %v", f.downloads)
	}
}

func TestEnsureFetchesNothingForAnInstalledTool(t *testing.T) {
	f := goodFixture(t)
	t.Setenv("PATH", os.Getenv("PATH"))
	if err := f.store.Install(t.Context(), "ast-grep"); err != nil {
		t.Fatal(err)
	}
	f.downloads = nil
	if err := f.store.Ensure(t.Context(), "ast-grep"); err != nil {
		t.Fatal(err)
	}
	if len(f.downloads) != 0 {
		t.Errorf("fetched an installed tool: %v", f.downloads)
	}
}

// Ensure reads PATH and then writes it, so two calls at once must not lose each other's entry.
// The loss depends on timing, so many calls start together, over several rounds.
func TestConcurrentEnsureCallsKeepEveryToolOnPath(t *testing.T) {
	const callers, rounds = 16, 50
	stores := make([]*toolstore.Store, callers)
	for i := range stores {
		f := goodFixture(t)
		if err := f.store.Install(t.Context(), "ast-grep"); err != nil {
			t.Fatal(err)
		}
		stores[i] = f.store
	}
	base := os.Getenv("PATH")
	for round := range rounds {
		t.Setenv("PATH", base)
		start := make(chan struct{})
		failures := make(chan error, callers)
		var wg sync.WaitGroup
		for _, store := range stores {
			wg.Go(func() {
				<-start
				if err := store.Ensure(t.Context(), "ast-grep"); err != nil {
					failures <- err
				}
			})
		}
		close(start)
		wg.Wait()
		close(failures)
		for err := range failures {
			t.Fatal(err)
		}
		onPath := filepath.SplitList(os.Getenv("PATH"))
		for i, store := range stores {
			dir := filepath.Join(store.Dir, "ast-grep", "0.50.0+linux-amd64")
			if !slices.Contains(onPath, dir) {
				t.Fatalf("round %d: the entry of caller %d was lost from PATH", round, i)
			}
		}
	}
}

func TestDefaultDirPrefersTheEnvironmentVariable(t *testing.T) {
	t.Setenv(toolstore.DirEnv, "/somewhere/tools")
	dir, err := toolstore.DefaultDir()
	if err != nil || dir != "/somewhere/tools" {
		t.Fatalf("got %q, %v", dir, err)
	}
	t.Setenv(toolstore.DirEnv, "")
	t.Setenv("XDG_CACHE_HOME", "/cache")
	dir, err = toolstore.DefaultDir()
	if err != nil || dir != "/cache/go-qa/tools" {
		t.Fatalf("got %q, %v", dir, err)
	}
}

func TestDefaultDirRefusesARelativeOverride(t *testing.T) {
	t.Setenv(toolstore.DirEnv, "relative/dir")
	if _, err := toolstore.DefaultDir(); err == nil {
		t.Fatal("want an error for a relative directory")
	}
}

func TestAGoToolIsReinstalledWhenTheGoToolchainChanges(t *testing.T) {
	f := goodFixture(t)
	if err := f.store.Install(t.Context(), "deadcode"); err != nil {
		t.Fatal(err)
	}
	f.store.GoVersion = func() (string, error) { return "go1.26.0", nil }
	if _, ok := f.store.Resolve("deadcode"); ok {
		t.Fatal("a tool built by go1.25.1 resolved under go1.26.0")
	}
	if err := f.store.Install(t.Context(), "deadcode"); err != nil {
		t.Fatal(err)
	}
	if len(f.goInstall) != 2 {
		t.Errorf("go install calls: %v", f.goInstall)
	}
}

// A Go tool's directory is named after the go version that built it, and Ensure puts that
// directory on PATH. A version string carrying the PATH list separator (Fedora's go reports
// go1.26.10-X:nodwarf5; a devel toolchain reports a date with colons and spaces) once made a
// directory no lookup could find: the tool was installed, and the gate still said it was missing.
func TestAGoToolIsFoundOnPathWhateverTheGoVersionContains(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{
		"go1.26.10-X:nodwarf5",
		"devel go1.27-0123abcd Tue Oct 13 12:00:00 2026 +0000",
	} {
		t.Run(version, func(t *testing.T) {
			f := goodFixture(t)
			t.Setenv("PATH", os.Getenv("PATH"))
			f.store.GoVersion = func() (string, error) { return version, nil }
			// The test binary stands in for the built tool: an executable PATH lookup accepts.
			f.store.GoInstall = func(_ context.Context, _, gobin string) error {
				return os.Symlink(exe, filepath.Join(gobin, "deadcode"))
			}
			if ensureErr := f.store.Ensure(t.Context(), "deadcode"); ensureErr != nil {
				t.Fatal(ensureErr)
			}
			found, lookErr := launch.Find("deadcode")
			if lookErr != nil {
				t.Fatalf("the installed tool is not on PATH: %v", lookErr)
			}
			if !strings.HasPrefix(found, f.store.Dir) {
				t.Errorf("deadcode resolved to %s, want the copy under %s", found, f.store.Dir)
			}
		})
	}
}

// A store directory that itself holds the PATH list separator (a GOQA_TOOLS_DIR with a colon)
// cannot be sanitised away, so Ensure refuses it rather than putting a broken entry on PATH.
func TestEnsureRefusesAToolDirectoryThatCannotBeAPathEntry(t *testing.T) {
	f := goodFixture(t)
	f.store.Dir = filepath.Join(f.store.Dir, "a"+string(os.PathListSeparator)+"b")
	t.Setenv("PATH", "/usr/bin")
	err := f.store.Ensure(t.Context(), "ast-grep")
	if err == nil || !strings.Contains(err.Error(), "PATH") {
		t.Fatalf("got %v, want a refusal naming PATH", err)
	}
	if got := os.Getenv("PATH"); got != "/usr/bin" {
		t.Errorf("PATH changed on refusal: %q", got)
	}
}

func TestAGoToolNeedsToKnowTheGoVersion(t *testing.T) {
	f := goodFixture(t)
	f.store.GoVersion = func() (string, error) { return "", errors.New("no go") }
	if err := f.store.Install(t.Context(), "deadcode"); err == nil || !strings.Contains(err.Error(), "no go") {
		t.Fatalf("got %v", err)
	}
}

func TestAFailedInstallLeavesNoToolDirectory(t *testing.T) {
	f := goodFixture(t)
	f.store.GoInstall = func(context.Context, string, string) error { return errors.New("build failed") }
	f.store.Download = func(context.Context, string, io.Writer) error { return errors.New("offline") }
	for _, name := range []string{"deadcode", "golangci-lint"} {
		if err := f.store.Install(t.Context(), name); err == nil {
			t.Fatalf("%s: want an error", name)
		}
	}
	dirs, err := os.ReadDir(f.store.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) != 0 {
		t.Errorf("left directories behind: %v", dirs)
	}
}

func TestAnArchiveBeyondTheSizeCapIsRefusedBeforeItIsHashed(t *testing.T) {
	f := goodFixture(t)
	f.store.MaxArchiveBytes = 16
	err := f.store.Install(t.Context(), "golangci-lint")
	if err == nil || !strings.Contains(err.Error(), "16 bytes") {
		t.Fatalf("want the cap named, got %v", err)
	}
	if left := entries(t, f.store.Dir); len(left) != 0 {
		t.Errorf("left files behind: %v", left)
	}
}

const golangciARM64URL = "https://github.com/golangci/golangci-lint/releases/download/v2.14.0/golangci-lint-2.14.0-linux-arm64.tar.gz"

// On linux/arm64 the arm64 archive is fetched and judged against the arm64 pin, not the amd64 one.
func TestInstallOnArm64FetchesTheArm64ArchiveAgainstTheArm64Pin(t *testing.T) {
	archive := tarGz(t, "golangci-lint-2.14.0-linux-arm64/golangci-lint", []byte("golangci-arm64"))
	lock, err := toolstore.ParseLock("[release]\ngolangci-lint = \"2.14.0\"\n[checksums]\ngolangci-lint = \"" + sum([]byte("the amd64 archive")) + "\"\n" +
		"[checksums.linux_arm64]\ngolangci-lint = \"" + sum(archive) + "\"\n")
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	store := &toolstore.Store{
		Dir: t.TempDir(), Lock: lock, Platform: "linux/arm64", Log: io.Discard,
		Download: func(_ context.Context, url string, w io.Writer) error {
			asked = append(asked, url)
			_, err := w.Write(archive)
			return err
		},
	}
	if err = store.Install(t.Context(), "golangci-lint"); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != golangciARM64URL {
		t.Errorf("downloaded %v, want %s", asked, golangciARM64URL)
	}
	if _, ok := store.Resolve("golangci-lint"); !ok {
		t.Error("the installed tool does not resolve")
	}
}

func TestInstallOnArm64RefusesAToolWithOnlyAnAmd64PinBeforeDownloading(t *testing.T) {
	lock, err := toolstore.ParseLock("[release]\ngolangci-lint = \"2.14.0\"\n[checksums]\ngolangci-lint = \"" + sum([]byte("x")) + "\"\n")
	if err != nil {
		t.Fatal(err)
	}
	downloaded := false
	store := &toolstore.Store{
		Dir: t.TempDir(), Lock: lock, Platform: "linux/arm64", Log: io.Discard,
		Download: func(context.Context, string, io.Writer) error {
			downloaded = true
			return nil
		},
	}
	err = store.Install(t.Context(), "golangci-lint")
	if err == nil || !strings.Contains(err.Error(), "[checksums.linux_arm64]") || downloaded {
		t.Fatalf("got %v, downloaded %v", err, downloaded)
	}
}

// One cache directory shared by an amd64 and an arm64 machine keeps each one's binary apart.
func TestOnePlatformNeverResolvesAnotherPlatformsInstall(t *testing.T) {
	archive := tarGz(t, "golangci-lint-2.14.0-linux-arm64/golangci-lint", []byte("arm"))
	lock, err := toolstore.ParseLock("[release]\ngolangci-lint = \"2.14.0\"\n[checksums]\ngolangci-lint = \"" + sum([]byte("amd")) + "\"\n" +
		"[checksums.linux_arm64]\ngolangci-lint = \"" + sum(archive) + "\"\n")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	newStore := func(platform string) *toolstore.Store {
		return &toolstore.Store{
			Dir: dir, Lock: lock, Platform: platform, Log: io.Discard,
			Download: func(_ context.Context, _ string, w io.Writer) error { _, err := w.Write(archive); return err },
		}
	}
	if err = newStore("linux/arm64").Install(t.Context(), "golangci-lint"); err != nil {
		t.Fatal(err)
	}
	if _, found := newStore("linux/amd64").Resolve("golangci-lint"); found {
		t.Error("the amd64 store resolved the arm64 install")
	}
	if _, found := newStore("linux/arm64").Resolve("golangci-lint"); !found {
		t.Error("the arm64 store lost its own install")
	}
}
