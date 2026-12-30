package cli_test

import (
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

// A graft changes what git reads as a commit's parents, and a push sends the commit's own.
func TestSecretScanWithTheRealGitleaksDoesNotFollowAGraft(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	writeIn(t, root, "b.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "add")
	gitIn(t, root, "rm", "-q", "b.txt")
	gitIn(t, root, "commit", "-q", "-m", "remove")
	shas, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD", "refs/remotes/origin/main").Output()
	if err != nil {
		t.Fatal(err)
	}
	// The graft takes the commit that added the token out of the range.
	writeIn(t, root, ".git/info/grafts", strings.Join(strings.Fields(string(shas)), " ")+"\n")
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

// The first commit of a history adds its files, whatever log.showRoot says.
func TestSecretScanWithTheRealGitleaksReadsARootCommit(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "switch", "-q", "--orphan", "apart")
	writeIn(t, root, "b.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", "b.txt")
	gitIn(t, root, "commit", "-q", "-m", "first")
	gitIn(t, root, "config", "log.showRoot", "false")
	code, out, errOut := scan(root, "--all")
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}
