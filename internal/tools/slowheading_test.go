package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// A run stopped by a slow-package block has no failing test, so its heading claims none.
func TestASlowPackageBlockIsNotHeadedAsAFailingTest(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Test.Timeout = "3s"
	exec.Ctx.Config.Test.SlowPackages = config.SlowBlock
	project(t, exec, map[string]string{
		"go.mod":    fixtureMod,
		"f.go":      libSource,
		"f_test.go": "package fixture\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) {\n\ttime.Sleep(1500 * time.Millisecond)\n}\n",
	})
	out := exec.Run(stepNamed(t, "test"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed || !strings.Contains(got, "error[test]: the test run did not pass in .") || !strings.Contains(got, "split the package") {
		t.Errorf("got %+v, %q", out, got)
	}
	if strings.Contains(got, "tests failed") {
		t.Errorf("a slow package is headed as a failing test: %q", got)
	}
}
