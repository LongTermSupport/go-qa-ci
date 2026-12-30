package suppression_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

const silenced = "package p\n\nfunc F() {} //nolint:unused // because\n"

func writeSilenced(t *testing.T, dir, name string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(silenced), 0o600); err != nil {
		t.Fatal(err)
	}
}

func found(t *testing.T, dir string) (suppressions, unparseable []string) {
	t.Helper()
	result, err := suppression.Scan(dir, suppression.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range result.Suppressions {
		suppressions = append(suppressions, s.String())
	}
	for _, bad := range result.Unparseable {
		unparseable = append(unparseable, bad.Path)
	}
	return suppressions, unparseable
}

// go's ./... leaves out what is below a vendor directory, not a package whose own directory is
// named vendor: that one is built and linted.
func TestScanReadsAPackageWhoseDirectoryIsNamedVendor(t *testing.T) {
	dir := t.TempDir()
	writeSilenced(t, dir, "internal/vendor/kept.go")
	writeSilenced(t, dir, "vendor/kept.go")
	writeSilenced(t, dir, "vendor/example.com/dep/dep.go")
	got, _ := found(t, dir)
	want := []string{"unused@internal/vendor/kept.go:3", "unused@vendor/kept.go:3"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// go compiles a .go file that is a symbolic link, so it is read through the link. One that leads
// out of the project cannot be read here, and is reported as unreadable rather than passed over.
func TestScanReadsASymlinkedGoFile(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeSilenced(t, dir, "testdata/source.txt")
	writeSilenced(t, outside, "away.go")
	for link, target := range map[string]string{
		"linked.go": filepath.Join("testdata", "source.txt"),
		"away.go":   filepath.Join(outside, "away.go"),
	} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	got, unparseable := found(t, dir)
	if !slices.Equal(got, []string{"unused@linked.go:3"}) || !slices.Equal(unparseable, []string{"away.go"}) {
		t.Errorf("got %v, unparseable %v", got, unparseable)
	}
}
