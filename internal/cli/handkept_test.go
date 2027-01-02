package cli_test

import (
	"path/filepath"
	"strings"
	"testing"
)

const handKeptTest = "package p\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nfunc TestX(t *testing.T) {\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))\n}\n"

// A narrowed run that selects no package skips analyzers, and is the run that most depends on a
// declaration being complete.
func TestRunChangedSummaryNamesThePackagesThatRestOnAHandKeptDeclaration(t *testing.T) {
	t.Setenv("CI", "")
	dir := module(t, "[[test.reads]]\nfiles = [\"data/**\"]\npackages = [\"p\"]\n")
	writeIn(t, dir, "p/p.go", "package p\n")
	writeIn(t, dir, "p/p_test.go", handKeptTest)
	writeIn(t, dir, "data/x.txt", "x\n")
	gitIn(t, dir, "init")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "initial")
	writeIn(t, dir, "notes.md", "read by nothing\n")
	code, out, errOut := run("--root", dir, "run", "--changed", "-t", "analyzers")
	want := "note[testreads]: p: a path built on os.Getwd is answered by a hand-kept declaration only, which this check cannot tell is complete: files = [\"data/**\"]\n"
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "skipped (no changed Go packages)") {
		t.Errorf("exit %d\n%s\n%s", code, out, errOut)
	}
}

func TestRunLimitedToAPathStillNamesTheHandKeptPackages(t *testing.T) {
	t.Setenv("CI", "")
	dir := module(t, "[[test.reads]]\nfiles = [\"data/**\"]\npackages = [\"p\"]\n")
	writeIn(t, dir, "p/p.go", "// Package p is a fixture.\npackage p\n")
	writeIn(t, dir, "p/p_test.go", handKeptTest)
	writeIn(t, dir, "q/q.go", "// Package q is a fixture.\npackage q\n")
	writeIn(t, dir, "data/x.txt", "x\n")
	gitIn(t, dir, "init")
	code, out, errOut := run("--root", dir, "run", "-p", filepath.Join(dir, "q"), "-t", "analyzers")
	if code != 0 || !strings.Contains(errOut, "note[testreads]: p: ") {
		t.Errorf("exit %d\n%s\n%s", code, out, errOut)
	}
}
