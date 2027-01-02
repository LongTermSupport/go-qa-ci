package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/launch"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

const (
	fixtureMod  = "module example.com/fixture\n\ngo 1.26\n"
	mainSource  = "package main\n\nfunc main() {}\n\nfunc unused() {}\n"
	libSource   = "package fixture\n\nfunc Used() int { return 1 }\n\nfunc Never() int { return 2 }\n"
	passingTest = "package fixture\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tif Used() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"
	failingTest = "package fixture\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tt.Fatal(\"deliberate failure\")\n}\n"
)

// project writes files into the executor's root.
func project(t *testing.T, exec tools.Executor, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(exec.Ctx.Root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCoverageGapBelowTheThresholdFailsWithErrorCoverage(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest})
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[coverage]: .: statement coverage 50.0% is below fail_under_statements = 80") || !strings.Contains(got, "Never") {
		t.Errorf("got %+v, %q", out, got)
	}
}

func TestCoverageAtTheThresholdPasses(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 50
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest})
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestCoverageNamesFailingTests(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": failingTest})
	out := exec.Run(stepNamed(t, "coverage"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[coverage]") || !strings.Contains(stderr.String(), "deliberate failure") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// docOnly declares a package with no statement of its own; testOnlyPassing and testOnlyFailing
// are its tests.
const (
	docOnly         = "// Package fixture holds only tests.\npackage fixture\n"
	testOnlyPassing = "package fixture\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {\n\tif 1+1 != 2 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"
	testOnlyFailing = "package fixture\n\nimport \"testing\"\n\nfunc TestNothing(t *testing.T) {\n\tt.Fatal(\"deliberate failure\")\n}\n"
)

// A scope with no coverable statement has nothing to fall short of the threshold: it passes, not
// "0.0% is below".
func TestCoverageOfAScopeWithNoStatementsHasNothingToJudge(t *testing.T) {
	t.Parallel()
	for _, shared := range []bool{false, true} {
		exec, stderr := executorFor(t, "")
		if shared {
			exec.Shared = tools.NewMeasurements()
		}
		project(t, exec, map[string]string{"go.mod": fixtureMod, "doc.go": docOnly, "f_test.go": testOnlyPassing})
		steps := []string{"coverage"}
		if shared {
			steps = []string{"test", "coverage"}
		}
		for _, name := range steps {
			if out := exec.Run(stepNamed(t, name)); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
				t.Errorf("shared %v, %s: got %+v, %q", shared, name, out, stderr)
			}
		}
	}
}

// The tests of a scope with no coverable statement still run, and a failing one still fails the
// coverage step.
func TestCoverageOfAScopeWithNoStatementsStillFailsAFailingTest(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "doc.go": docOnly, "f_test.go": testOnlyFailing})
	out := exec.Run(stepNamed(t, "coverage"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[coverage]") || !strings.Contains(stderr.String(), "deliberate failure") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// Only a scope with no statement at all is exempt: a package with none beside one with statements
// below the threshold is still judged on those statements, and fails.
func TestCoverageOfAScopeWithSomeStatementsBelowTheThresholdStillFails(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{
		"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest,
		"empty/doc.go": "// Package empty holds only tests.\npackage empty\n", "empty/e_test.go": strings.Replace(testOnlyPassing, "package fixture", "package empty", 1),
	})
	out := exec.Run(stepNamed(t, "coverage"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "statement coverage 50.0% is below fail_under_statements = 80") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// countingTest appends a line to runs.log each time it executes, so a test can count how many go
// test runs a sequence of steps cost.
const countingTest = "package fixture\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestUsed(t *testing.T) {\n" +
	"\tf, err := os.OpenFile(\"runs.log\", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)\n\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
	"\tdefer f.Close()\n\tif _, err := f.WriteString(\"run\\n\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n\tif Used() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"

func goTestRuns(t *testing.T, root string) int {
	t.Helper()
	dir, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := dir.ReadFile("runs.log")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "run\n")
}

func TestTestAndCoverageStepsShareOneTestRun(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 50
	exec.Shared = tools.NewMeasurements()
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": countingTest})
	for _, name := range []string{"test", "coverage"} {
		if out := exec.Run(stepNamed(t, name)); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
			t.Fatalf("%s: got %+v, %q", name, out, stderr)
		}
	}
	if runs := goTestRuns(t, exec.Ctx.Root); runs != 1 {
		t.Errorf("the test and coverage steps ran the tests %d times; one run must feed both verdicts", runs)
	}
}

func TestTheSharedCoverageVerdictStillFailsBelowTheThreshold(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Shared = tools.NewMeasurements()
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest})
	if out := exec.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed {
		t.Fatalf("test: got %+v, %q", out, stderr)
	}
	out := exec.Run(stepNamed(t, "coverage"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "statement coverage 50.0% is below fail_under_statements = 80") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestCoverageAloneStillMeasuresItself(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Coverage.FailUnderStatements = 50
	exec.Shared = tools.NewMeasurements()
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": countingTest})
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Fatalf("got %+v, %q", out, stderr)
	}
	if runs := goTestRuns(t, exec.Ctx.Root); runs != 1 {
		t.Errorf("got %d runs", runs)
	}
}

// shuffleProbe fails unless the tests run in random order (-shuffle=on).
const shuffleProbe = "package fixture\n\nimport (\n\t\"flag\"\n\t\"testing\"\n)\n\nfunc TestShuffled(t *testing.T) {\n" +
	"\tif got := flag.Lookup(\"test.shuffle\").Value.String(); got != \"on\" {\n\t\tt.Errorf(\"-shuffle=%s\", got)\n\t}\n}\n"

// The cache is on by default; test.cache = false is the opt-out, and reruns every test shuffled.
func TestTestCacheOffRerunsEveryTestShuffled(t *testing.T) {
	t.Parallel()
	for _, cache := range []bool{true, false} {
		exec, stderr := executorFor(t, "")
		exec.Ctx.Config.Test.Cache = cache
		project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": shuffleProbe})
		out := exec.Run(stepNamed(t, "test"))
		if passed := out.Kind == pipeline.KindPassed; passed == cache {
			t.Errorf("cache=%v: got %+v, %q", cache, out, stderr)
		}
	}
}

func TestUntidyGoModFailsMod(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{
		"go.mod":     fixtureMod + "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
		"main.go":    "package main\n\nfunc main() {}\n",
	})
	out := exec.Run(stepNamed(t, "mod"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[mod]: .: go.mod or go.sum is not tidy") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestTidyModulePassesMod(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "main.go": "package main\n\nfunc main() {}\n"})
	if out := exec.Run(stepNamed(t, "mod")); out.Kind != pipeline.KindPassed || stderr.Len() != 0 {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestTestFailureFailsTestWithItsOutput(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": failingTest})
	out := exec.Run(stepNamed(t, "test"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[test]: the test run did not pass in .") || !strings.Contains(stderr.String(), "deliberate failure") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestPassingTestsPass(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest})
	if out := exec.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestATestFailureStopsLaterRunners(t *testing.T) {
	t.Parallel()
	exec, _ := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": failingTest})
	exec.Ctx.Config.Tools.Record = false
	steps, err := tools.Select([]string{"test", "coverage", "mutants"}, exec.Ctx.Config)
	if err != nil {
		t.Fatal(err)
	}
	report := pipeline.Execute(steps, exec, false)
	if report.Passed || len(report.Results) != 1 || report.Results[0].Step.Name != "test" {
		t.Errorf("got %+v", report)
	}
}

func TestMutantsOffIsSkippedAndSaysSo(t *testing.T) {
	t.Parallel()
	exec, _ := executorFor(t, "")
	out := exec.Run(stepNamed(t, "mutants"))
	if out.Kind != pipeline.KindSkipped || !strings.Contains(out.Reason, "off") {
		t.Errorf("got %+v", out)
	}
}

func TestMutantsDiffRunsGremlinsAgainstTheBase(t *testing.T) {
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Mutants.Mode = config.MutantsDiff
	project(t, exec, map[string]string{"go.mod": fixtureMod})
	log := faketool.Install(t, "gremlins", faketool.Spec{})
	if out := exec.Run(stepNamed(t, "mutants")); out.Kind != pipeline.KindPassed || stderr.Len() != 0 {
		t.Fatalf("got %+v, %q", out, stderr)
	}
	calls := faketool.Calls(t, log)
	if len(calls) != 1 || !strings.Contains(calls[0], "\tunleash --config ") || !strings.HasSuffix(calls[0], "/gremlins.yaml --diff origin/main") {
		t.Errorf("calls: %q", calls)
	}
}

func TestMutantsSurvivorsFailWithErrorMutants(t *testing.T) {
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Mutants.Mode = config.MutantsFull
	project(t, exec, map[string]string{"go.mod": fixtureMod})
	faketool.Install(t, "gremlins", faketool.Spec{Stdout: "LIVED f.go:3\n", Code: 10})
	out := exec.Run(stepNamed(t, "mutants"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[mutants]") || !strings.Contains(stderr.String(), "LIVED f.go:3") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

const vulnStream = `{"osv":{"id":"GO-2000-0001","summary":"Panic in parsing"}}
{"finding":{"osv":"GO-2000-0001","fixed_version":"v1.1.0","trace":[{"module":"example.org/dep","version":"v1.0.0","package":"example.org/dep/parse","function":"Parse"},{"module":"example.com/fixture","package":"example.com/fixture","function":"main","position":{"filename":"main.go","line":5}}]}}
`

func TestVulnReportsAReachedVulnerabilityUnderItsAdvisoryID(t *testing.T) {
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod})
	faketool.Install(t, "govulncheck", faketool.Spec{Stdout: vulnStream})
	out := exec.Run(stepNamed(t, "vuln"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[GO-2000-0001]: Panic in parsing") || !strings.Contains(stderr.String(), "--> main.go:5") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

const vulnRecord = `[[exception]]
rule = "GO-2000-0001"
path = "main.go"
covers = "findings"
justification = "the parser is only fed our own checked-in fixtures, never input from outside the process"
`

func TestVulnExceptionLicensesTheAdvisoryAndGoesStaleOnceItIsFixed(t *testing.T) {
	exec, stderr := executorFor(t, vulnRecord)
	project(t, exec, map[string]string{"go.mod": fixtureMod})
	faketool.Install(t, "govulncheck", faketool.Spec{Stdout: vulnStream})
	if out := exec.Run(stepNamed(t, "vuln")); out.Kind != pipeline.KindPassed || stderr.Len() != 0 {
		t.Fatalf("licensed: got %+v, %q", out, stderr)
	}
	faketool.Install(t, "govulncheck", faketool.Spec{})
	out := exec.Run(stepNamed(t, "vuln"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[gqaci.record.stale]") {
		t.Errorf("fixed advisory: got %+v, %q", out, stderr)
	}
}

func TestDeadcodeFailsAnUnreachableFunctionAndSkipsLibraries(t *testing.T) {
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "main.go": mainSource})
	faketool.Install(t, "deadcode", faketool.Spec{Stdout: `[{"Name":"main","Path":"example.com/fixture","Funcs":[{"Name":"unused","Position":{"File":"main.go","Line":5,"Col":6}}]}]`})
	out := exec.Run(stepNamed(t, "deadcode"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "error[deadcode]") || !strings.Contains(stderr.String(), "--> main.go:5") {
		t.Fatalf("got %+v, %q", out, stderr)
	}
	library, _ := executorFor(t, "")
	project(t, library, map[string]string{"go.mod": fixtureMod, "f.go": libSource})
	if out := library.Run(stepNamed(t, "deadcode")); out.Kind != pipeline.KindSkipped {
		t.Errorf("library: got %+v", out)
	}
}

const (
	helperCaller = "package lib\n\nfunc Value() int { return helper() }\n"
	helperInTest = "package lib\n\nimport \"testing\"\n\nfunc helper() int { return 1 }\n\nfunc TestValue(t *testing.T) {\n\tif Value() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n"
)

func TestBuildFailsAProductionFileThatCallsATestOnlyHelperAndNamesThePackage(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "lib/lib.go": helperCaller, "lib/lib_test.go": helperInTest})
	out := exec.Run(stepNamed(t, "build"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[build]: .: the packages do not compile without their tests") ||
		!strings.Contains(got, "example.com/fixture/lib") || !strings.Contains(got, "undefined: helper") {
		t.Errorf("got %+v, %q", out, got)
	}
	if testOut := exec.Run(stepNamed(t, "test")); testOut.Kind != pipeline.KindPassed {
		t.Errorf("the fixture must be invisible to the test step: %+v", testOut)
	}
}

func TestBuildPassesACleanModule(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "lib/lib.go": "package lib\n\nfunc Value() int { return 1 }\n"})
	if out := exec.Run(stepNamed(t, "build")); out.Kind != pipeline.KindPassed || stderr.Len() != 0 {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

func TestBuildCoversANestedModule(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Modules = []string{"nested"}
	project(t, exec, map[string]string{
		"go.mod":                 fixtureMod,
		"main.go":                "package main\n\nfunc main() {}\n",
		"nested/go.mod":          "module example.com/nested\n\ngo 1.26\n",
		"nested/lib/lib.go":      helperCaller,
		"nested/lib/lib_test.go": helperInTest,
	})
	out := exec.Run(stepNamed(t, "build"))
	got := stderr.String()
	if _, statErr := os.Stat(filepath.Join(exec.Ctx.Root, "fixture")); statErr == nil {
		t.Error("the build left the binary of the root main package behind")
	}
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[build]: nested:") || !strings.Contains(got, "example.com/nested/lib") {
		t.Errorf("got %+v, %q", out, got)
	}
}

func TestBuildWithoutTheGoToolFailsTheStepWithTheReason(t *testing.T) {
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "lib/lib.go": "package lib\n"})
	// Only go is missing: git, which the stage asks what to leave out, is still found.
	gitPath, err := launch.Find("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(gitPath, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out := exec.Run(stepNamed(t, "build"))
	if out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "go not found on PATH") {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// hasFinding reports whether stderr carries a finding; the timing report a passing test run prints is not one.
func hasFinding(stderr string) bool { return strings.Contains(stderr, "error[") }
