package gitscope_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
)

// A repository git will not read is not the same as no repository: read as none, nothing is
// ignored and what no commit holds is judged as the project's.
func TestARepositoryGitRefusesIsAnError(t *testing.T) {
	root := tree(t, map[string]string{"p/p.go": "package p\n", "untracked/d/x.go": "package x\n"}, true)
	if err := os.WriteFile(filepath.Join(root, ".git", "config"), []byte("[broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"at the top": root, "below it": filepath.Join(root, "p")} {
		if got, err := gitscope.Ignored(context.Background(), dir); err == nil {
			t.Errorf("%s: got %v and no error", name, got)
		}
	}
}
