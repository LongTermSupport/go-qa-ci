package bashlimitscore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func revision(t *testing.T, dir, name string) string {
	t.Helper()
	out, err := (OSGit{}).Run(context.Background(), dir, "rev-parse", name)
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", name, err)
	}
	return strings.TrimSpace(out)
}

// A replace ref or a graft that gives origin's tip the branch as its parent moves the merge base to
// HEAD, where the raise is already in place. A push sends neither, so the raise is still one.
func TestACommittedRaiseIsCaughtThoughGitIsToldOfAnotherHistory(t *testing.T) {
	rewrites := map[string]func(t *testing.T, clone string){
		"replace ref": func(t *testing.T, clone string) {
			t.Helper()
			gitIn(t, clone, "replace", "--graft", "origin/main", "HEAD")
		},
		"graft": func(t *testing.T, clone string) {
			t.Helper()
			line := revision(t, clone, "origin/main") + " " + revision(t, clone, "HEAD") + "\n"
			put(t, clone, filepath.Join(".git", "info", "grafts"), line)
		},
	}
	for name, rewrite := range rewrites {
		t.Run(name, func(t *testing.T) {
			clone := clonedRepo(t)
			gitIn(t, clone, "checkout", "-q", "-b", "feature")
			put(t, clone, "files/bin/long", script(90))
			put(t, clone, allowlistRel, Allowlist{"files/bin/long": {Code: 90, Stmts: 90}, "run.bash": {Code: 500, Stmts: 500}}.Format())
			gitIn(t, clone, "add", "-A")
			gitIn(t, clone, "commit", "-q", "-m", "raise the record", "--no-verify")
			// origin's default branch moves on, so that it is not an ancestor of HEAD.
			gitIn(t, clone, "checkout", "-q", "main")
			put(t, clone, "docs.md", "d\n")
			gitIn(t, clone, "add", "-A")
			gitIn(t, clone, "commit", "-q", "-m", "main moves on", "--no-verify")
			gitIn(t, clone, "update-ref", "refs/remotes/origin/main", "main")
			gitIn(t, clone, "checkout", "-q", "feature")
			rewrite(t, clone)
			wantFail(t, "unpushed raise", runRaw(t, clone), "files/bin/long", "raised")
		})
	}
}
