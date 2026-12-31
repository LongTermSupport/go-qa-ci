package ci_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/ci"
)

// The cache key below exists only in a directory git ignores. Where git refuses the repository the
// step cannot know that, so it must fail and not count the file.
func TestARefusedRepositoryIsNotAPassOfTheCacheKey(t *testing.T) {
	root := gitRepo(t, map[string]string{"old/go.sum": "", ciWorkflow: setupGo + "          cache-dependency-path: \"**/go.sum\"\n"})
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ci.Scan(root, ci.Options{}); err == nil {
		t.Errorf("got %v and no error", got)
	}
}
