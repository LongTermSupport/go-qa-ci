package changed_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

func revision(t *testing.T, dir, name string) string {
	t.Helper()
	cmd := launchtest.Command(t, "git", "rev-parse", name)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", name, err)
	}
	return strings.TrimSpace(string(out))
}

// A replace ref or a graft that gives the tip of main the branch as its parent moves the merge base
// to HEAD. A push sends neither, so what the branch commits stays in scope.
func TestBaseCoversACommittedChangeThoughGitIsToldOfAnotherHistory(t *testing.T) {
	rewrites := map[string]func(t *testing.T, dir string){
		"replace ref": func(t *testing.T, dir string) {
			t.Helper()
			git(t, dir, "replace", "--graft", "main", "feature")
		},
		"graft": func(t *testing.T, dir string) {
			t.Helper()
			write(t, dir, ".git/info/grafts", revision(t, dir, "main")+" "+revision(t, dir, "feature")+"\n")
		},
	}
	for name, rewrite := range rewrites {
		t.Run(name, func(t *testing.T) {
			dir := project(t)
			git(t, dir, "checkout", "-b", "feature")
			write(t, dir, "mid/mid.go", "package mid\n\nimport \""+module+"/leaf\"\n\nfunc Mid() int { return leaf.Leaf() + 1 }\n")
			git(t, dir, "commit", "-am", "change mid")
			git(t, dir, "checkout", "main")
			write(t, dir, "docs.md", "d\n")
			git(t, dir, "add", "-A")
			git(t, dir, "commit", "-m", "main moves on")
			git(t, dir, "checkout", "feature")
			rewrite(t, dir)
			if got := compute(t, dir, "main").Packages[""]; !slices.Equal(got, []string{"./mid", "./top"}) {
				t.Fatalf("packages %v", got)
			}
		})
	}
}
