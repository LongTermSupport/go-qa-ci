// Package gitenv is the environment go-qa's own git commands run in, so that what they print is the
// same whatever the caller's environment or repository says of how to read it.
package gitenv

import "os"

// asPushed has git read each commit and its parents as a push sends them: not what git replace shows
// in a commit's place, nor the parents a graft gives it. The graft file named cannot exist, and git
// says nothing of one that does not. It also has git read a pathspec as go-qa writes it: "*.go" is
// every Go file at every depth.
var asPushed = []string{
	"GIT_NO_REPLACE_OBJECTS=1",
	"GIT_GRAFT_FILE=/dev/null/no-grafts",
	"GIT_GLOB_PATHSPECS=0",
	"GIT_LITERAL_PATHSPECS=0",
	"GIT_NOGLOB_PATHSPECS=0",
	"GIT_ICASE_PATHSPECS=0",
}

// Overrides are the variables to set over the caller's own environment.
func Overrides() []string { return append([]string(nil), asPushed...) }

// Environ is the caller's environment with Overrides set.
func Environ() []string { return append(os.Environ(), asPushed...) }
