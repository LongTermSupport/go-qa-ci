package runners_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// slowFixture is a module whose one test sleeps 1.5 s: over a third of a 3 s limit (1 s), far under
// the limit itself, so a run that passes can still say the package is slow.
func slowFixture(t *testing.T) string {
	t.Helper()
	return module(t, map[string]string{
		"f.go":      passingSource,
		"f_test.go": "package fixture\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) {\n\ttime.Sleep(1500 * time.Millisecond)\n}\n",
	})
}

func TestARunWithASlowPackageReportsItAndStillPasses(t *testing.T) {
	var report bytes.Buffer
	output, passed, err := runners.Test(ctx(), slowFixture(t), runners.TestPlan{Timeout: "3s", Report: &report})
	if err != nil || !passed {
		t.Fatalf("report mode must pass: got %q, %v, %v", output, passed, err)
	}
	if !strings.Contains(report.String(), "of the 3s limit (test.timeout)") {
		t.Errorf("the slow package was not reported:\n%s", report.String())
	}
}

func TestARunWithASlowPackageInBlockModeFailsNamingTheWaysOut(t *testing.T) {
	plan := runners.TestPlan{Timeout: "3s", SlowMode: config.SlowBlock}
	output, passed, err := runners.Test(ctx(), slowFixture(t), plan)
	if err != nil {
		t.Fatal(err)
	}
	if passed || !strings.Contains(output, "split the package") || !strings.Contains(output, "of the 3s limit (test.timeout)") {
		t.Errorf("block mode: passed %t, output:\n%s", passed, output)
	}
}

// The run that measures each package on its own is one more place the tests run.
func TestThePerPackageRunJudgesSlowPackagesToo(t *testing.T) {
	plan := runners.TestPlan{Timeout: "3s", SlowMode: config.SlowBlock}
	_, err := runners.MeasurePackages(ctx(), slowFixture(t), nil, plan)
	if err == nil || !strings.Contains(err.Error(), "split the package") {
		t.Errorf("block mode in the per-package run: %v", err)
	}
	// The tests passed; it is the run that did not.
	if err != nil && strings.Contains(err.Error(), "tests failed") {
		t.Errorf("a slow package is headed as a failing test: %v", err)
	}
}

func TestThePerPackageRunReportsASlowPackage(t *testing.T) {
	var report bytes.Buffer
	_, err := runners.MeasurePackages(ctx(), slowFixture(t), nil, runners.TestPlan{Timeout: "3s", Report: &report})
	if err != nil || !strings.Contains(report.String(), "of the 3s limit (test.timeout)") {
		t.Errorf("got %v\n%s", err, report.String())
	}
}

func TestThePerPackageRunExplainsATimeOut(t *testing.T) {
	_, err := runners.MeasurePackages(ctx(), slowFixture(t), nil, runners.TestPlan{Timeout: "1s"})
	if err == nil || !strings.Contains(err.Error(), "covers all of its tests together") {
		t.Errorf("got %v", err)
	}
}

// The coverage run is the other place the tests run, and the same judgement applies there.
func TestTheMeasuredRunJudgesSlowPackagesToo(t *testing.T) {
	plan := runners.TestPlan{Timeout: "3s", SlowMode: config.SlowBlock}
	output, passed, _, err := runners.TestAndMeasure(ctx(), slowFixture(t), nil, plan)
	if err != nil {
		t.Fatal(err)
	}
	if passed || !strings.Contains(output, "split the package") {
		t.Errorf("block mode in the measured run: passed %t, output:\n%s", passed, output)
	}
}
