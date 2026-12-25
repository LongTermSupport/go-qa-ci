package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

func twoPackages() map[string]string {
	return map[string]string{
		"go.mod":      fixtureMod,
		"a/a.go":      strings.Replace(libSource, "package fixture", "package a", 1),
		"a/a_test.go": strings.Replace(passingTest, "package fixture", "package a", 1),
		"b/b.go":      strings.Replace(libSource, "package fixture", "package b", 1),
		"b/b_test.go": strings.Replace(passingTest, "package fixture", "package b", 1),
	}
}

// The shards test disjoint packages, judge no coverage themselves, and the merge judges all of it:
// two packages at 50% each are 50% together, below a threshold of 80, and above one of 50.
func TestShardsTestTheirShareAndTheMergeJudgesTheCoverage(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, twoPackages())
	profiles := t.TempDir()
	for index := 1; index <= 2; index++ {
		shard := exec
		shard.Ctx.Shard = tools.Shard{Index: index, Count: 2}
		shard.Ctx.CoverageOut = profiles
		if out := shard.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed {
			t.Fatalf("shard %d: %+v, %q", index, out, stderr)
		}
		if out := shard.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindSkipped {
			t.Errorf("a shard judged coverage: %+v", out)
		}
	}
	if !strings.Contains(stderr.String(), "shard 1 of 2: 1 of 2 packages") {
		t.Errorf("the shard did not say its share: %q", stderr)
	}
	merge := exec
	merge.Ctx.MergeCoverage = profiles
	if out := merge.Run(stepNamed(t, "test")); out.Kind != pipeline.KindSkipped {
		t.Errorf("the merge ran tests: %+v", out)
	}
	if out := merge.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "statement coverage 50.0% is below fail_under_statements = 80") {
		t.Errorf("below the threshold: %+v, %q", out, stderr)
	}
	merge.Ctx.Config.Coverage.FailUnderStatements = 50
	if out := merge.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindPassed {
		t.Errorf("at the threshold: %+v", out)
	}
}

func TestMergeFailsWhenAShardLeftNoProfile(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, twoPackages())
	profiles := t.TempDir()
	shard := exec
	shard.Ctx.Shard = tools.Shard{Index: 1, Count: 2}
	shard.Ctx.CoverageOut = profiles
	if out := shard.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed {
		t.Fatalf("%+v, %q", out, stderr)
	}
	exec.Ctx.MergeCoverage = profiles
	if out := exec.Run(stepNamed(t, "coverage")); out.Kind != pipeline.KindFailed || !strings.Contains(stderr.String(), "shard 2 of 2") {
		t.Errorf("%+v, %q", out, stderr)
	}
}

func TestAShardWithNoPackageLeavesAnEmptyProfile(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	project(t, exec, map[string]string{"go.mod": fixtureMod, "f.go": libSource, "f_test.go": passingTest})
	exec.Ctx.Shard = tools.Shard{Index: 2, Count: 2}
	exec.Ctx.CoverageOut = t.TempDir()
	if out := exec.Run(stepNamed(t, "test")); out.Kind != pipeline.KindPassed {
		t.Fatalf("%+v, %q", out, stderr)
	}
	if !strings.Contains(stderr.String(), "0 of 1 packages") {
		t.Errorf("%q", stderr)
	}
}
