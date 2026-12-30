package cli_test

import (
	osexec "os/exec"
	"path/filepath"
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

// go-qa reads the range itself too: a graft that gives origin's branch the parent HEAD would leave
// it nothing to scan.
func TestSecretScanCountsTheRangeWithoutAGraft(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	writeIn(t, root, "b.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "add")
	shas, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "refs/remotes/origin/main", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, root, ".git/info/grafts", strings.Join(strings.Fields(string(shas)), " ")+"\n")
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

// The settings that change what git log prints leave each finding its commit.
func TestSecretScanWithTheRealGitleaksNamesTheCommitUnderTheUsersLogSettings(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	// Stands for ssh-keygen, so that a commit can carry a signature that no key made. No allowed
	// signers are named, so git says on stderr that it cannot verify one it is asked to show.
	signer := filepath.Join(t.TempDir(), "signer")
	writeExecutable(t, signer, "#!/bin/sh\n"+
		"for last; do :; done\n"+
		"printf '%s\\n' '-----BEGIN SSH SIGNATURE-----' made-up '-----END SSH SIGNATURE-----' >\"$last.sig\"\n")
	for setting, value := range map[string]string{
		"log.date": "relative", "format.pretty": "oneline", "log.abbrevCommit": "true",
		"log.showSignature": "true", "i18n.logOutputEncoding": "UTF-16",
	} {
		t.Run(setting, func(t *testing.T) {
			root := scanRepo(t)
			writeIn(t, root, "b.txt", madeUpToken()+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "-c", "gpg.format=ssh", "-c", "gpg.ssh.program="+signer, "-c", "user.signingkey="+signer,
				"-c", "commit.gpgsign=true", "commit", "-q", "-m", "add")
			sha, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
			if err != nil {
				t.Fatal(err)
			}
			gitIn(t, root, "config", setting, value)
			code, out, errOut := scan(root)
			// Twelve characters, so an abbreviated name is not enough.
			if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:1 in commit "+string(sha)[:12]) {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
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
