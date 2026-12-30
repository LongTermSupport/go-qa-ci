package cli_test

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

// reportWithoutCommit is gitleaks' report of a finding whose commit it lost.
const reportWithoutCommit = `[{"RuleID":"some-rule","File":"dir/a.txt","StartLine":7,"Commit":""}]`

// resolvedMerge merges a branch that changed file into the current branch, which changed it too,
// writes a made-up token into it as the resolution, and returns the merge's short name.
func resolvedMerge(t *testing.T, root, side, file string) string {
	t.Helper()
	writeIn(t, root, file, "base\n")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "add it")
	gitIn(t, root, "switch", "-q", "-c", side)
	writeIn(t, root, file, "theirs\n")
	gitIn(t, root, "commit", "-q", "-a", "-m", "theirs")
	gitIn(t, root, "switch", "-q", "change")
	writeIn(t, root, file, "ours\n")
	gitIn(t, root, "commit", "-q", "-a", "-m", "ours")
	gitIn(t, root, "merge", "-q", "-s", "ours", "--no-ff", "--no-commit", side)
	writeIn(t, root, file, "one\n"+madeUpToken()+"\n")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "merge")
	out, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out[:12])
}

// Every ref includes a merge the current branch does not hold.
func TestSecretScanWithTheRealGitleaksNamesAMergeOnlyAnotherRefHolds(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	// Only a file whose name holds the word that begins a commit costs gitleaks the merge's
	// commit, so only its finding needs the list of merges.
	merged := resolvedMerge(t, root, "side", "commit.txt")
	gitIn(t, root, "tag", "kept")
	gitIn(t, root, "switch", "-q", "-c", "elsewhere", "HEAD^1")
	gitIn(t, root, "branch", "-q", "-f", "change", "HEAD")
	// Only the tag holds the merge now: a scan of the current branch has nothing to find.
	if code, out, errOut := scan(root); code != 0 {
		t.Fatalf("the current branch holds the merge: got %d\n%s%s", code, out, errOut)
	}
	code, out, errOut := scan(root, "--all")
	for _, want := range []string{"github-pat at commit.txt:2 in commit " + merged, "1 finding(s)"} {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
		}
	}
}

// A finding no merge of the range accounts for is still reported.
func TestSecretScanKeepsAFindingWhoseCommitNoMergeAccountsFor(t *testing.T) {
	fakeScanner(t, faketool.Spec{Code: foundCode, Stdout: reportWithoutCommit})
	code, out, errOut := scan(scanRepo(t))
	if code != 1 || !strings.Contains(errOut, "some-rule at dir/a.txt:7 in a commit gitleaks did not name") ||
		!strings.Contains(errOut, "1 finding(s)") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

func TestSecretScanDoesNotRunWhereAMergeCannotBeScannedAlone(t *testing.T) {
	root := scanRepo(t)
	resolvedMerge(t, root, "side", "c.txt")
	bin := t.TempDir()
	// A gitleaks that fails only when asked for one merge alone.
	writeExecutable(t, filepath.Join(bin, "gitleaks"), "#!/bin/sh\n"+
		"case \" $* \" in *--no-walk*) echo boom >&2; exit 1 ;; esac\n"+
		"printf '%s' '"+gitLogStart+gitLogEnd+"' >>\"$GIT_TRACE2_EVENT\"\n"+
		"printf '%s' '"+reportWithoutCommit+"'\n"+
		"exit 3\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out, errOut := scan(root)
	// What the scan of the range found is still reported.
	for _, want := range []string{"did not run", "boom", "some-rule at dir/a.txt:7 "} {
		if code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
		}
	}
}

func TestSecretScanKeepsItsFindingsWhereTheMergesCannotBeListed(t *testing.T) {
	root := scanRepo(t)
	bin := t.TempDir()
	// A gitleaks that leaves the repository's configuration unreadable to the git that runs next.
	writeExecutable(t, filepath.Join(bin, "gitleaks"), "#!/bin/sh\n"+
		"printf '[broken\\n' >>.git/config\n"+
		"printf '%s' '"+gitLogStart+gitLogEnd+"' >>\"$GIT_TRACE2_EVENT\"\n"+
		"printf '%s' '"+reportWithoutCommit+"'\n"+
		"exit 3\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out, errOut := scan(root)
	for _, want := range []string{"did not run", "git rev-list", "some-rule at dir/a.txt:7 "} {
		if code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
		}
	}
}

// Each finding whose commit gitleaks loses is given the merge it is in, over a range and over
// every ref.
func TestSecretScanWithTheRealGitleaksNamesEachOfSeveralMerges(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, args := range map[string][]string{"a range": nil, "every ref": {"--all"}} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			// git's note names the file, and these names hold the word that begins a commit.
			first := resolvedMerge(t, root, "one", "commit-one.txt")
			second := resolvedMerge(t, root, "two", "commit-two.txt")
			code, out, errOut := scan(root, args...)
			for _, want := range []string{
				"github-pat at commit-one.txt:2 in commit " + first,
				"github-pat at commit-two.txt:2 in commit " + second,
				"2 finding(s)",
			} {
				if code != 1 || !strings.Contains(errOut, want) {
					t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
				}
			}
		})
	}
}
