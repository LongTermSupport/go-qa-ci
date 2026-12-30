package cli_test

import (
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

// A push sends a commit, not what git replace shows in its place.
func TestSecretScanWithTheRealGitleaksReadsTheFilesAPushSends(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	writeIn(t, root, "b.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "rotate")
	sha, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The replacement is the same commit without the file.
	clean, err := launchtest.Command(t, "git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false", "commit-tree", "-m", "rotate", "-p", "HEAD^", "HEAD^^{tree}").Output()
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "replace", "HEAD", strings.TrimSpace(string(clean)))
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 in commit "+string(sha[:12])) {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

// A replacement can also take a commit out of the range altogether.
func TestSecretScanWithTheRealGitleaksReadsACommitReplacedByOneOutOfTheRange(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	writeIn(t, root, "b.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "rotate")
	gitIn(t, root, "replace", "HEAD", "refs/remotes/origin/main")
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}
