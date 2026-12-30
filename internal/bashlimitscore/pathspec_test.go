package bashlimitscore

import "testing"

// The environment can change how git reads a pathspec; the allowlist committed before is still read.
func TestARaiseIsCaughtWhateverTheEnvironmentSaysOfPathspecs(t *testing.T) {
	for _, variable := range []string{"GIT_ICASE_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_LITERAL_PATHSPECS", "GIT_NOGLOB_PATHSPECS"} {
		t.Run(variable, func(t *testing.T) {
			root := repo(t)
			put(t, root, "files/bin/long", script(90))
			put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 90, Stmts: 90}, "run.bash": {Code: 500, Stmts: 500}}.Format())
			t.Setenv(variable, "1")
			wantFail(t, "raise", run(t, root, "--base", "HEAD"), "files/bin/long", "raised")
		})
	}
}
