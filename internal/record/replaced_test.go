package record_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

func writeFile(t *testing.T, root, rel, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func revision(t *testing.T, root, name string) string {
	t.Helper()
	cmd := launchtest.Command(t, "git", "rev-parse", name)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// A replace ref or a graft that gives the tip of main the branch as its parent moves the merge base
// to HEAD, where the raise is already in place. A push sends neither, so the raise is still one.
func TestACommittedRaiseIsCaughtThoughGitIsToldOfAnotherHistory(t *testing.T) {
	rewrites := map[string]func(t *testing.T, root string){
		"replace ref": func(t *testing.T, root string) {
			t.Helper()
			git(t, root, "replace", "--graft", "main", "feature")
		},
		"graft": func(t *testing.T, root string) {
			t.Helper()
			line := revision(t, root, "main") + " " + revision(t, root, "feature") + "\n"
			writeFile(t, root, ".git/info/grafts", line)
		},
	}
	for name, rewrite := range rewrites {
		t.Run(name, func(t *testing.T) {
			signedOn := today(t).AddDays(-3)
			root := repoWith(t, recordText(t, 1, signedOn, "a.go"))
			git(t, root, "checkout", "-q", "-b", "feature")
			commitRecord(t, root, recordText(t, 2, signedOn, "a.go", "b.go"))
			git(t, root, "checkout", "-q", "main")
			writeFile(t, root, "docs.md", "d\n")
			git(t, root, "add", ".")
			git(t, root, "commit", "-q", "-m", "main moves on")
			git(t, root, "checkout", "-q", "feature")
			rewrite(t, root)
			assertOne(t, ratchetFindings(gate(t, root, false)), finding.RecordRatchet, "raised from 1 to 2")
		})
	}
}
