package cli_test

import (
	osexec "os/exec"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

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
