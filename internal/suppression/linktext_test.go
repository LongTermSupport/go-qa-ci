package suppression_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

// A link may lead to a file that git ignores, and a parser's error quotes what it could not read.
// The message for a link that does not parse therefore carries none of the parser's text.
func TestScanDoesNotQuoteAFileReachedThroughALink(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "testdata"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testdata", "local.txt"), []byte("quotable: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{".golangci.yml", "linked.go", "staticcheck.conf"} {
		if err := os.Symlink(filepath.Join("testdata", "local.txt"), filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	result, err := suppression.Scan(dir, suppression.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Unparseable) != 3 {
		t.Fatalf("got %v, want all three links reported", result.Unparseable)
	}
	for _, bad := range result.Unparseable {
		if strings.Contains(bad.Message, "quot") || !strings.Contains(bad.Message, "symbolic link") {
			t.Errorf("%s: %q", bad.Path, bad.Message)
		}
	}
}
