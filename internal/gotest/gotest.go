// Package gotest knows which go test flags defeat Go's test cache, for the runner that must not
// pass them on a cacheable run and the stage check that refuses them outside a full run, and which
// leave tests unrun, for the runner that must accept none of them.
package gotest

import (
	"slices"
	"strings"
)

// rerunFlagNames are the go test flags that make go rerun a test whose inputs did not change:
// -count with any value, and -shuffle, which go never caches, also as the test binary's own
// -test.count and -test.shuffle (after -args).
var rerunFlagNames = []string{"count", "shuffle", "test.count", "test.shuffle"}

// unrunFlagNames are the go test flags that leave some or every test unrun while go test still
// exits 0: a selection (-run, -skip, -short), a listing (-list), a run that only prints or only
// compiles (-n, -c), -exec, which runs another program in place of the test binary, and -overlay,
// which has go read another file in place of a test file, or none.
var unrunFlagNames = []string{"run", "skip", "short", "list", "n", "c", "exec", "overlay", "test.run", "test.skip", "test.short", "test.list"}

// RerunFlag reports the first of args that makes go test rerun a test the cache already holds,
// with one dash or two, with its value after = or as the next argument.
func RerunFlag(args []string) (string, bool) {
	return flagNamed(args, rerunFlagNames)
}

// UnrunFlag reports the first of args that has go test leave tests unrun.
func UnrunFlag(args []string) (string, bool) {
	return flagNamed(args, unrunFlagNames)
}

// flagNamed reports the first of args that is one of the named flags. An argument may be quoted,
// which GOFLAGS allows.
func flagNamed(args, names []string) (string, bool) {
	for _, arg := range args {
		unquoted := strings.TrimLeft(arg, `'"`)
		if !strings.HasPrefix(unquoted, "-") {
			continue
		}
		name := strings.TrimLeft(unquoted, "-")
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		if slices.Contains(names, name) {
			return arg, true
		}
	}
	return "", false
}
