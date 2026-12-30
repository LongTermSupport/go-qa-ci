package scripts_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

// gitLine is the one line git prints in dir.
func gitLine(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := launchtest.Command(t, "git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the file and commits it.
func commit(t *testing.T, repo, name, content string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, name), content)
	git(t, repo, "add", name)
	git(t, repo, "commit", "-q", "-m", "clean subject")
}

// cleanBase is a fixture whose one commit holds nothing to find.
func cleanBase(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t)
	commit(t, f.repo, "notes.txt", "clean\n")
	return f
}

// hideByTextconv has git show the file's changes through a program that prints nothing.
func hideByTextconv(t *testing.T, repo, name string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, ".git", "info", "attributes"), name+" diff=hide\n")
	git(t, repo, "config", "diff.hide.textconv", "true")
}

// What a user's settings, or the repository's own replaced history, hide from git's output is still
// committed and still pushed, so the scan still finds it.
func TestScanReadsPastWhatHidesContentFromGit(t *testing.T) {
	const term = "has " + plantedTerm + "\n"
	cases := map[string]struct {
		mode  string
		plant func(t *testing.T, repo string)
	}{
		"staged, an external diff program": {"--staged", func(t *testing.T, repo string) {
			t.Helper()
			writeFile(t, filepath.Join(repo, "added.txt"), term)
			git(t, repo, "add", "added.txt")
			git(t, repo, "config", "diff.external", "true")
		}},
		"staged, a textconv program": {"--staged", func(t *testing.T, repo string) {
			t.Helper()
			writeFile(t, filepath.Join(repo, "added.txt"), term)
			git(t, repo, "add", "added.txt")
			hideByTextconv(t, repo, "added.txt")
		}},
		"history, a textconv program": {"--history", func(t *testing.T, repo string) {
			t.Helper()
			commit(t, repo, "added.txt", term)
			hideByTextconv(t, repo, "added.txt")
		}},
		"range, a textconv program": {"--range", func(t *testing.T, repo string) {
			t.Helper()
			commit(t, repo, "added.txt", term)
			hideByTextconv(t, repo, "added.txt")
		}},
		"history, a root commit under log.showRoot": {"--history", func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "checkout", "-q", "--orphan", "other")
			commit(t, repo, "added.txt", term)
			git(t, repo, "config", "log.showRoot", "false")
		}},
		"history, what only a merge adds under log.diffMerges": {"--history", func(t *testing.T, repo string) {
			t.Helper()
			main := gitLine(t, repo, "symbolic-ref", "--short", "HEAD")
			git(t, repo, "checkout", "-q", "-b", "side")
			commit(t, repo, "side.txt", "side\n")
			git(t, repo, "checkout", "-q", main)
			commit(t, repo, "main.txt", "main\n")
			git(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
			commit(t, repo, "added.txt", term)
			git(t, repo, "config", "log.diffMerges", "off")
		}},
		"history, a commit message under i18n.logOutputEncoding": {"--history", func(t *testing.T, repo string) {
			t.Helper()
			git(t, repo, "commit", "-q", "--allow-empty", "-m", term)
			git(t, repo, "config", "i18n.logOutputEncoding", "UTF-16")
		}},
		"history, a replaced commit": {"--history", func(t *testing.T, repo string) {
			t.Helper()
			base := gitLine(t, repo, "rev-parse", "HEAD")
			commit(t, repo, "added.txt", term)
			stand := gitLine(t, repo, "commit-tree", base+"^{tree}", "-p", base, "-m", "clean subject")
			git(t, repo, "replace", gitLine(t, repo, "rev-parse", "HEAD"), stand)
		}},
		"tree, a replaced file": {"--tree", func(t *testing.T, repo string) {
			t.Helper()
			commit(t, repo, "added.txt", term)
			writeFile(t, filepath.Join(repo, ".git", "stand"), "clean\n")
			stand := gitLine(t, repo, "hash-object", "-w", filepath.Join(".git", "stand"))
			git(t, repo, "replace", gitLine(t, repo, "rev-parse", "HEAD:added.txt"), stand)
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := cleanBase(t)
			args := []string{tc.mode}
			if tc.mode == "--range" {
				args = append(args, gitLine(t, f.repo, "rev-parse", "HEAD")+"..HEAD")
			}
			if err := os.MkdirAll(filepath.Join(f.repo, ".git", "info"), 0o700); err != nil {
				t.Fatal(err)
			}
			tc.plant(t, f.repo)
			out, code := scan(t, f.repo, f.denylist, args...)
			assertLeaksNothing(t, out, code, "matched at ")
		})
	}
}
