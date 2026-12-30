package record_test

import (
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/finding"
)

// The environment can change how git reads a pathspec; the record committed before is still found.
func TestARaiseIsCaughtWhateverTheEnvironmentSaysOfPathspecs(t *testing.T) {
	for _, variable := range []string{"GIT_ICASE_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_LITERAL_PATHSPECS", "GIT_NOGLOB_PATHSPECS"} {
		t.Run(variable, func(t *testing.T) {
			signedOn := today(t).AddDays(-3)
			root := repoWith(t, recordText(t, 1, signedOn, "a.go"))
			writeRecord(t, root, recordText(t, 2, signedOn, "a.go", "b.go"))
			t.Setenv(variable, "1")
			assertOne(t, ratchetFindings(gate(t, root, false)), finding.RecordRatchet, "raised from 1 to 2")
		})
	}
}
