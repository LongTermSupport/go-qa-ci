package ci_test

import (
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/ci"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

// gitRepo is repo as a git work tree that ignores old/.
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	files[".gitignore"] = "/old/\n"
	root := repo(t, files)
	cmd := launchtest.Command(t, "git", "-c", "init.defaultBranch=main", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return root
}

// No checkout on the forge holds what git ignores, so an ignored clone names no release of this
// project's.
func TestAnIgnoredGoModIsNotJudged(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaA), "v1.2.2": tagged("v1.2.2", shaB)})
	found, unchecked, err := ci.ScanPins(gitRepo(t, map[string]string{
		ciWorkflow:       gate(shaA),
		"qa/go.mod":      requiring(release),
		"old/x/go.mod":   requiring("v1.2.2"),
		"old/bad/go.mod": "module (\n",
	}))
	if err != nil || len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v, %v", found, unchecked, err)
	}
}

func TestAnIgnoredGoSumIsNotACacheKey(t *testing.T) {
	root := gitRepo(t, map[string]string{"old/go.sum": "", ciWorkflow: setupGo + "          cache-dependency-path: \"**/go.sum\"\n"})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}
