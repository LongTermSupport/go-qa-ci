package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

const (
	passingNestedTest = "package rules\n\nimport \"testing\"\n\nfunc TestRules(t *testing.T) {}\n"
	failingNestedTest = "package rules\n\nimport \"testing\"\n\nfunc TestRules(t *testing.T) { t.Fatal(\"rule table drifted\") }\n"
	nestedRulesSource = "package rules\n\nfunc Count() int { return 27 }\n\nfunc Unused() int { return 1 }\n"
)

// A consumer keeps its own rules in a nested module named by analyzers.module, outside ./... of
// the root. The module's own tests must run in the test step, and a failure there fails the gate
// with the module named.
func TestTestStepRunsTheTestsOfTheNestedAnalyzersModule(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Analyzers.Module = "qa"
	project(t, exec, map[string]string{
		"go.mod":                 fixtureMod,
		"lib/lib.go":             "package lib\n\nfunc One() int { return 1 }\n",
		"qa/go.mod":              "module example.com/fixture/qa\n\ngo 1.26\n",
		"qa/rules/rules.go":      nestedRulesSource,
		"qa/rules/rules_test.go": failingNestedTest,
	})
	out := exec.Run(stepNamed(t, "test"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[test]: the test run did not pass in qa") || !strings.Contains(got, "rule table drifted") {
		t.Errorf("a failing test in the nested analyzers module must fail the gate: %+v, %q", out, got)
	}
}

func TestTestStepPassesWhenTheNestedAnalyzersModuleTestsPass(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Analyzers.Module = "qa"
	project(t, exec, map[string]string{
		"go.mod":                 fixtureMod,
		"lib/lib.go":             "package lib\n\nfunc One() int { return 1 }\n",
		"qa/go.mod":              "module example.com/fixture/qa\n\ngo 1.26\n",
		"qa/rules/rules.go":      nestedRulesSource,
		"qa/rules/rules_test.go": passingNestedTest,
	})
	if out := exec.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// Without analyzers.module the test step is what it was: a nested module nobody named is not run.
func TestTestStepLeavesAnUnnamedNestedModuleAlone(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{
		"go.mod":                 fixtureMod,
		"lib/lib.go":             "package lib\n\nfunc One() int { return 1 }\n",
		"qa/go.mod":              "module example.com/fixture/qa\n\ngo 1.26\n",
		"qa/rules/rules.go":      nestedRulesSource,
		"qa/rules/rules_test.go": failingNestedTest,
	})
	if out := exec.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed || hasFinding(stderr.String()) {
		t.Errorf("got %+v, %q", out, stderr)
	}
}

// The nested module's coverage is reported, not judged: it never fails the coverage step, however
// low. The root module is still judged against the threshold.
func TestCoverageStepReportsButDoesNotJudgeTheNestedAnalyzersModule(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Analyzers.Module = "qa"
	exec.Ctx.Config.Coverage.FailUnderStatements = 90
	project(t, exec, map[string]string{
		"lib/lib_test.go":        "package lib\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
		"go.mod":                 fixtureMod,
		"lib/lib.go":             "package lib\n\nfunc One() int { return 1 }\n",
		"qa/go.mod":              "module example.com/fixture/qa\n\ngo 1.26\n",
		"qa/rules/rules.go":      nestedRulesSource,
		"qa/rules/rules_test.go": passingNestedTest,
	})
	out := exec.Run(stepNamed(t, "coverage"))
	got := stderr.String()
	if out.Kind != pipeline.KindPassed || !strings.Contains(got, "note[coverage]: qa:") || strings.Contains(got, "error[coverage]") {
		t.Errorf("got %+v, %q", out, got)
	}
}
