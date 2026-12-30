package suppression_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

// go's ./... takes a package under node_modules like any other, so the linters run on it and a
// directive there silences them. It is scanned; a git-ignored node_modules is left out as any
// ignored path is.
func TestScanReadsGoUnderNodeModules(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "node_modules", "kept", "kept.go")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("package kept\n\nfunc F() {} //nolint:unused // because\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := suppression.Scan(dir, suppression.Options{})
	if err != nil || len(result.Suppressions) != 1 {
		t.Errorf("got %v, %v", result.Suppressions, err)
	}
	result, err = suppression.Scan(dir, suppression.Options{Ignored: []string{"node_modules/"}})
	if err != nil || len(result.Suppressions) != 0 {
		t.Errorf("ignored: got %v, %v", result.Suppressions, err)
	}
}
