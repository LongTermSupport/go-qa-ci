package cli_test

import (
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

func TestSecretScanDoesNotPassWhereTheMessagesCannotBeScanned(t *testing.T) {
	for name, row := range map[string]struct {
		messages faketool.Spec
		says     string
	}{
		"gitleaks fails on them": {faketool.Spec{Code: 1, Stderr: "boom\n"}, "boom"},
		"a finding in no message": {
			faketool.Spec{Code: foundCode, Stdout: reportOfOne},
			"in no commit message",
		},
	} {
		t.Run(name, func(t *testing.T) {
			fakeScanner(t, faketool.Spec{Stdout: "[]", When: map[string]faketool.Spec{"dir": row.messages}})
			code, out, errOut := scan(scanRepo(t))
			if code != 2 || !strings.Contains(errOut, "did not run") || !strings.Contains(errOut, row.says) {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// gitleaks skips a file whose first bytes look like a binary format, and a message can start with
// any of them.
func TestSecretScanWithTheRealGitleaksReadsMessagesThatLookLikeBinaryFiles(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	// at is a subject whose mark starts at that byte of the message.
	at := func(offset int, mark string) string {
		return strings.Repeat("x", offset) + mark
	}
	for name, subject := range map[string]string{
		"an executable":             "MZ rotate",
		"a PDF":                     "%PDF-1.7 rotate",
		"PostScript":                "%!PS rotate",
		"bzip2":                     "BZh9 rotate",
		"SQLite":                    "SQLi rotate",
		"a DICOM mark at 128":       at(128, "DICM rotate"),
		"a tar mark at 257":         at(257, "ustar rotate"),
		"an ISO 9660 mark at 32769": at(32769, "CD001 rotate"),
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			message := t.TempDir()
			writeIn(t, message, "m", subject+"\n\n"+madeUpToken()+"\n")
			gitIn(t, root, "commit", "-q", "--allow-empty", "-F", filepath.Join(message, "m"))
			code, out, errOut := scan(root)
			if code != 1 || !strings.Contains(errOut, "github-pat at (commit message):3 ") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// gitleaks skips a path its default rules allow, and the temporary directory can lie under one.
func TestSecretScanWithTheRealGitleaksReadsMessagesUnderAnAllowedTemporaryDirectory(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "rotate "+madeUpToken())
	temp := t.TempDir()
	writeIn(t, temp, "node_modules/kept", "")
	t.Setenv("TMPDIR", filepath.Join(temp, "node_modules"))
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "(commit message):1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

// A push sends a commit, not what git replace shows in its place.
func TestSecretScanWithTheRealGitleaksReadsTheMessageAPushSends(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "rotate "+madeUpToken())
	clean, err := launchtest.Command(t, "git", "-C", root, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false", "commit-tree", "-m", "rotate", "-p", "HEAD^", "HEAD^{tree}").Output()
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "replace", "HEAD", strings.TrimSpace(string(clean)))
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "(commit message):1 ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

func TestSecretScanKeepsFileFindingsWhereTheMessagesCannotBeScanned(t *testing.T) {
	fakeScanner(t, faketool.Spec{
		Code: foundCode, Stdout: reportOfOne,
		When: map[string]faketool.Spec{"dir": {Code: 1, Stderr: "boom\n"}},
	})
	code, out, errOut := scan(scanRepo(t))
	for _, want := range []string{"some-rule at dir/a.txt:7 ", "did not run", "boom"} {
		if code != 2 || !strings.Contains(errOut, want) {
			t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
		}
	}
}

// A push publishes a commit's message with its files.
func TestSecretScanWithTheRealGitleaksReadsCommitMessages(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, args := range map[string][]string{"a range": nil, "every ref": {"--all"}} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			value := madeUpToken()
			writeIn(t, root, "b.txt", "one\n")
			gitIn(t, root, "add", ".")
			// The token is on the third line of the message and in no file.
			gitIn(t, root, "commit", "-q", "-m", "rotate", "-m", "the old one was "+value)
			sha, shaErr := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
			if shaErr != nil {
				t.Fatal(shaErr)
			}
			code, out, errOut := scan(root, args...)
			for _, want := range []string{
				"github-pat at (commit message):3 in commit " + string(sha[:12]),
				"1 finding(s)",
				"reword the message",
				"rotate",
			} {
				if code != 1 || !strings.Contains(errOut, want) {
					t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
				}
			}
			if strings.Contains(out+errOut, value) {
				t.Error("the value was printed")
			}
		})
	}
}
