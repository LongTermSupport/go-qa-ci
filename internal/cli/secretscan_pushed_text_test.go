package cli_test

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

// objectID is the first twelve characters of the object name names in root.
func objectID(t *testing.T, root, name string) string {
	t.Helper()
	out, err := launchtest.Command(t, "git", "-C", root, "rev-parse", name).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out[:12])
}

// sideBranches makes two branches off main, each adding a file of its own, and returns to change.
func sideBranches(t *testing.T, root string) {
	t.Helper()
	for _, side := range []string{"one", "two"} {
		gitIn(t, root, "switch", "-q", "-c", side, "main")
		writeIn(t, root, side+".txt", side+"\n")
		gitIn(t, root, "add", ".")
		gitIn(t, root, "commit", "-q", "-m", side)
	}
	gitIn(t, root, "switch", "-q", "change")
}

func wantFindings(t *testing.T, root string, args []string, wants ...string) {
	t.Helper()
	code, out, errOut := scan(root, args...)
	for _, want := range wants {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("%q: no %q: got %d\n%s%s", args, want, code, out, errOut)
		}
	}
	if strings.Contains(out+errOut, madeUpToken()) {
		t.Error("the value was printed")
	}
}

func wantClean(t *testing.T, root string, args ...string) {
	t.Helper()
	if code, out, errOut := scan(root, args...); code != 0 {
		t.Errorf("%q: got %d\n%s%s", args, code, out, errOut)
	}
}

// git has no automatic merge to compare a merge of three parents with: what it adds is what is new
// against every one of them.
func TestSecretScanWithTheRealGitleaksReadsWhatAMergeOfThreeParentsAdds(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, args := range map[string][]string{"a range": nil, "every ref": {"--all"}} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			sideBranches(t, root)
			gitIn(t, root, "merge", "-q", "--no-ff", "--no-commit", "one", "two")
			writeIn(t, root, "m.txt", "one\n"+madeUpToken()+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "three parents")
			wantFindings(t, root, args, "github-pat at m.txt:2 in commit "+objectID(t, root, "HEAD"), "1 finding(s)")
		})
	}
}

// The same added line starts a run of added lines against one parent and not against another, and
// gitleaks counts its columns differently in the two.
func TestSecretScanWithTheRealGitleaksReadsAMergesLineThatItsParentsDiffDiffer(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	commit := func(file, content, message string) {
		writeIn(t, root, file, content)
		gitIn(t, root, "add", ".")
		gitIn(t, root, "commit", "-q", "-m", message)
	}
	commit("f.txt", "a\n", "base of the file")
	gitIn(t, root, "branch", "one")
	gitIn(t, root, "branch", "two")
	commit("c.txt", "c\n", "ours")
	gitIn(t, root, "switch", "-q", "one")
	commit("f.txt", "a\nx\n", "one")
	gitIn(t, root, "switch", "-q", "two")
	commit("two.txt", "two\n", "two")
	gitIn(t, root, "switch", "-q", "change")
	gitIn(t, root, "merge", "-q", "--no-ff", "--no-commit", "one", "two")
	commit("f.txt", "a\nx\n"+madeUpToken()+"\n", "three parents")
	wantFindings(t, root, nil, "github-pat at f.txt:3 in commit "+objectID(t, root, "HEAD"), "1 finding(s)")
}

// Which lines a merge added is git's answer, and the user can tell git to look past commits.
func TestSecretScanWithTheRealGitleaksReadsAMergeTheUserHasBlameIgnore(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	sideBranches(t, root)
	// One character short of a token, so git takes the merge's line for this one edited.
	writeIn(t, root, "f.txt", madeUpToken()[:39]+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "ours")
	gitIn(t, root, "merge", "-q", "--no-ff", "--no-commit", "one", "two")
	writeIn(t, root, "f.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "three parents")
	merge, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	writeIn(t, root, ".git/ignored-revisions", string(merge))
	gitIn(t, root, "config", "blame.ignoreRevsFile", ".git/ignored-revisions")
	wantFindings(t, root, nil, "github-pat at f.txt:1 in commit "+objectID(t, root, "HEAD"), "1 finding(s)")
}

// What one parent already held is not the merge's, though it is new against the others.
func TestSecretScanWithTheRealGitleaksDoesNotGiveAMergeWhatAParentHeld(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "switch", "-q", "-c", "published", "main")
	writeIn(t, root, "p.txt", madeUpToken()+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "published")
	gitIn(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitIn(t, root, "switch", "-q", "-c", "two", "main")
	writeIn(t, root, "two.txt", "two\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "two")
	gitIn(t, root, "switch", "-q", "change")
	gitIn(t, root, "merge", "-q", "--no-ff", "-m", "three parents", "published", "two")
	wantClean(t, root)
}

func TestSecretScanDoesNotRunWhereAMergeOfThreeParentsCannotBeScanned(t *testing.T) {
	root := scanRepo(t)
	sideBranches(t, root)
	gitIn(t, root, "merge", "-q", "--no-ff", "-m", "three parents", "one", "two")
	bin := t.TempDir()
	// A gitleaks that fails only when asked for one merge alone.
	writeExecutable(t, filepath.Join(bin, "gitleaks"), "#!/bin/sh\n"+
		"case \" $* \" in *--no-walk*) echo boom >&2; exit 1 ;; esac\n"+
		"printf '%s' '"+gitLogStart+gitLogEnd+"' >>\"$GIT_TRACE2_EVENT\"\n"+
		"printf '%s' '[]'\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	code, out, errOut := scan(root)
	if code != 2 || !strings.Contains(errOut, "did not run") || !strings.Contains(errOut, "boom") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

// A pushed tag publishes its message.
func TestSecretScanWithTheRealGitleaksReadsTagMessages(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, args := range map[string][]string{"a range": nil, "every ref": {"--all"}} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			gitIn(t, root, "tag", "-a", "-m", "rotate", "-m", "the old one was "+madeUpToken(), "v1")
			wantFindings(t, root, args, "github-pat at (tag message):3 in tag "+objectID(t, root, "v1"), "1 finding(s)")
		})
	}
}

// A tag of a tag pushes both.
func TestSecretScanWithTheRealGitleaksReadsATagBehindATag(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "tag", "-a", "-m", "rotate "+madeUpToken(), "inner")
	inner := objectID(t, root, "inner")
	gitIn(t, root, "tag", "-a", "-m", "outer", "outer", "inner")
	gitIn(t, root, "tag", "-d", "inner")
	wantFindings(t, root, nil, "github-pat at (tag message):1 in tag "+inner)
}

// A tag on a commit the range does not hold is not part of it; every ref includes it.
func TestSecretScanWithTheRealGitleaksReadsATagOutsideTheRangeOnlyUnderAll(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "tag", "-a", "-m", "rotate "+madeUpToken(), "old", "main")
	wantClean(t, root)
	wantFindings(t, root, []string{"--all"}, "(tag message):1 in tag "+objectID(t, root, "old"))
}

// A note is pushed with its ref, whichever that is.
func TestSecretScanWithTheRealGitleaksReadsTheNotesOfARange(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, ref := range map[string]string{"the usual ref": "commits", "another ref": "review"} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			gitIn(t, root, "notes", "--ref="+ref, "add", "-m", "rotate "+madeUpToken())
			wantFindings(t, root, nil, "github-pat at (note):1 in commit "+objectID(t, root, "HEAD"), "1 finding(s)")
		})
	}
}

// Every ref holds the notes' own commits, whose files the scan of the log reads.
func TestSecretScanWithTheRealGitleaksFindsANoteUnderAll(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "notes", "add", "-m", "rotate "+madeUpToken())
	wantFindings(t, root, []string{"--all"}, "github-pat at ", "1 finding(s)")
}
