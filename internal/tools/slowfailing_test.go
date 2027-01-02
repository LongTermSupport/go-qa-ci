package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// A run that is both slow and failing says both, under a heading true of either.
func TestASlowPackageWithAFailingTestSaysBoth(t *testing.T) {
	t.Parallel()
	exec, stderr := executorFor(t, "")
	exec.Ctx.Config.Test.Timeout = "3s"
	exec.Ctx.Config.Test.SlowPackages = config.SlowBlock
	project(t, exec, map[string]string{
		"go.mod":    fixtureMod,
		"f.go":      libSource,
		"f_test.go": "package fixture\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) {\n\ttime.Sleep(1500 * time.Millisecond)\n\tt.Fatal(\"deliberate failure\")\n}\n",
	})
	out := exec.Run(stepNamed(t, "test"))
	got := stderr.String()
	if out.Kind != pipeline.KindFailed {
		t.Fatalf("got %+v, %q", out, got)
	}
	for _, want := range []string{"error[test]: the test run did not pass in .", "deliberate failure", "split the package"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing from %q", want, got)
		}
	}
}
