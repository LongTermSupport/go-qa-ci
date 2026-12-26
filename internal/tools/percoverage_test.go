package tools_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// funcs is a package source of n one-statement functions, F1 to Fn.
func funcs(pkg string, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n", pkg)
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "\nfunc F%d() int { return %d }\n", i, i)
	}
	return b.String()
}

// callsFirst is a test that reaches the first k functions of its package.
func callsFirst(pkg string, k int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "package %s\n\nimport \"testing\"\n\nfunc TestReach(t *testing.T) {\n", pkg)
	for i := 1; i <= k; i++ {
		fmt.Fprintf(&b, "\tF%d()\n", i)
	}
	b.WriteString("}\n")
	return b.String()
}

// halfAndWhole is a module of package a, tested to half of its statements, and package b, tested
// to all of its: the whole-suite figure is 80 percent, above a floor of 70, while a is at 50.
func halfAndWhole() map[string]string {
	return map[string]string{
		"go.mod":      fixtureMod,
		"a/a.go":      funcs("a", 2),
		"a/a_test.go": callsFirst("a", 1),
		"b/b.go":      funcs("b", 3),
		"b/b_test.go": callsFirst("b", 3),
	}
}

func TestPerPackageNamesAPackageUnderTheFloorBehindAPassingTotal(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 70
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, halfAndWhole())
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	for _, want := range []string{"error[coverage]", "example.com/fixture/a", "50.0%", "fail_under_statements = 70", "whole suite: 80.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if out.Kind != pipeline.KindFailed {
		t.Errorf("got %+v, want a failure", out)
	}
	for line := range strings.Lines(got) {
		if strings.HasPrefix(line, "error[") && strings.Contains(line, "example.com/fixture/b") {
			t.Errorf("a package above the floor was named: %q", line)
		}
	}
}

// Shards test their share and the merge judges the profiles; the tests ran elsewhere, so the merge
// does not run them again for a figure of each package, and says so.
func TestPerPackageIsNotJudgedOverMergedShardProfilesAndSaysSo(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 50
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, twoPackages())
	profiles := t.TempDir()
	for index := 1; index <= 2; index++ {
		shard := exec
		shard.Ctx.Shard = tools.Shard{Index: index, Count: 2}
		shard.Ctx.CoverageOut = profiles
		if out := shard.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed {
			t.Fatalf("shard %d: %+v, %q", index, out, stderr)
		}
	}
	merge := exec
	merge.Ctx.MergeCoverage = profiles
	out := merge.Run(stepNamed(t, "coverage"))
	if out.Kind != pipeline.KindPassed || !strings.Contains(stderr.String(), "note[coverage]: .: coverage.per_package is not judged over merged shard profiles") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestPerPackageOffJudgesTheTotalOnly(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 70
	project(t, exec, halfAndWhole())
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestPerPackagePassesWhenEveryPackageIsAtTheFloor(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 70
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, map[string]string{"go.mod": fixtureMod, "b/b.go": funcs("b", 3), "b/b_test.go": callsFirst("b", 3)})
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// A package with statements and no test of its own is at 0.0 percent: the commonest package under
// the floor, and not one a rule for packages with no statement may swallow.
func TestPerPackageNamesAPackageWithStatementsAndNoTests(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, map[string]string{
		"go.mod":   fixtureMod,
		"big/b.go": funcs("big", 10), "big/b_test.go": callsFirst("big", 10),
		"untested/u.go": funcs("untested", 1),
	})
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "example.com/fixture/untested") || !strings.Contains(got, "0.0%") {
		t.Errorf("got %+v, %q", out, got)
	}
}

func TestPerPackageLeavesAPackageWithNoStatementAlone(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, map[string]string{
		"go.mod":   fixtureMod,
		"big/b.go": funcs("big", 10), "big/b_test.go": callsFirst("big", 10),
		"nothing/doc.go": "// Package nothing holds no statement.\npackage nothing\n",
	})
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// A test of one package that reaches the code of another lifts the whole-suite figure, not the
// other package's own.
func TestPerPackageDoesNotCreditATestOfAnotherPackage(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.PerPackage = true
	project(t, exec, map[string]string{
		"go.mod":         fixtureMod,
		"low/low.go":     "package low\n\nfunc Low() int { return 1 }\n",
		"high/h.go":      "package high\n\nimport \"example.com/fixture/low\"\n\nfunc High() int { return low.Low() }\n",
		"high/h_test.go": "package high\n\nimport \"testing\"\n\nfunc TestHigh(t *testing.T) {\n\tHigh()\n}\n",
	})
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "example.com/fixture/low") || !strings.Contains(got, "whole suite: 100.0%") {
		t.Errorf("got %+v, %q", out, got)
	}
}

// changedBoth is a module whose leaf is covered and whose importer mid holds a gap, with both
// changed since the commit: the two together stand at 40 percent, above a floor of 30, while mid
// alone stands at 25. The unrelated package's own test fails if the run reaches it.
func changedBoth(t *testing.T, perPackage bool) (tools.Executor, *bytes.Buffer) {
	t.Helper()
	root := diffProject(t, map[string]string{"mid/mid.go": midGap})
	put(t, root, map[string]string{
		"leaf/leaf.go": leafChanged,
		"mid/mid.go":   midGap + "\n// Extra is a fixture.\nfunc Extra() {}\n",
	})
	exec, stderr := narrowed(t, root)
	exec.Ctx.Config.Coverage.FailUnderStatements = 30
	exec.Ctx.Config.Coverage.PerPackage = perPackage
	return exec, stderr
}

func TestPerPackageInAChangedRunNamesTheChangedPackageUnderTheFloorOnly(t *testing.T) {
	t.Parallel()
	exec, stderr := changedBoth(t, true)
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[coverage]: .: "+diffMod+"/mid: statement coverage 25.0% on its own") {
		t.Fatalf("got %+v, %q", out, got)
	}
	for line := range strings.Lines(got) {
		if strings.HasPrefix(line, "error[") && (strings.Contains(line, diffMod+"/leaf") || strings.Contains(line, diffMod+"/other")) {
			t.Errorf("a package above the floor, or outside the change, was named: %q", line)
		}
	}
}

func TestPerPackageOffInAChangedRunPassesTheSameProject(t *testing.T) {
	t.Parallel()
	exec, stderr := changedBoth(t, false)
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// An importer is tested with the change but is not part of it: its own gap is not judged.
func TestPerPackageInAChangedRunLeavesAnUntouchedImporterAlone(t *testing.T) {
	t.Parallel()
	root := diffProject(t, map[string]string{"mid/mid.go": midGap})
	put(t, root, map[string]string{"leaf/leaf.go": leafChanged})
	exec, stderr := narrowed(t, root)
	exec.Ctx.Config.Coverage.FailUnderStatements = 30
	exec.Ctx.Config.Coverage.PerPackage = true
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}
