package suppression_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

func symlink(t *testing.T, dir, target, link string) {
	t.Helper()
	if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
		t.Fatal(err)
	}
}

// go ignores a file whose name starts with "." or "_", an editor's dangling lock link among them,
// and does not follow a link to a directory.
func TestScanPassesOverALinkGoIgnores(t *testing.T) {
	dir := t.TempDir()
	writeSilenced(t, dir, "real/kept.go")
	symlink(t, dir, "someone@host.1", ".#main.go")
	symlink(t, dir, "nowhere", "_old.go")
	symlink(t, dir, "real", "linked_dir.go")
	got, unparseable := found(t, dir)
	if !slices.Equal(got, []string{"unused@real/kept.go:3"}) || len(unparseable) != 0 {
		t.Errorf("got %v, unparseable %v", got, unparseable)
	}
}

// A file git ignores is in no commit, and what is found in it would be quoted in the log: a link
// to one is reported and the file is not read.
func TestScanDoesNotReadAnIgnoredFileThroughALink(t *testing.T) {
	dir := t.TempDir()
	writeSilenced(t, dir, "local/kept.go")
	symlink(t, dir, filepath.Join("local", "kept.go"), "linked.go")
	result, err := suppression.Scan(dir, suppression.Options{Ignored: []string{"local/"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Suppressions) != 0 {
		t.Errorf("read the ignored file: %v", result.Suppressions)
	}
	if len(result.Unparseable) != 1 || result.Unparseable[0].Path != "linked.go" {
		t.Errorf("got %v, want the link reported", result.Unparseable)
	}
}
