package runners_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// A GOFLAGS that has go test leave tests unrun gives a clean result for tests nobody ran, so no run
// accepts it, cached or forced.
func TestARunRefusesGOFLAGSThatLeaveTestsUnrun(t *testing.T) {
	// The test fails wherever it runs, and skips itself under -short.
	dir := module(t, map[string]string{
		"f.go":      passingSource,
		"f_test.go": "package fixture\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif testing.Short() {\n\t\tt.Skip()\n\t}\n\tt.Fatal(\"ran\")\n}\n",
	})
	for _, flags := range []string{"-run=^$", "--run=NoSuchTest", "-skip=.", "-list=.", "-short", "-n", "-exec=true", "'-run=^$'"} {
		t.Run(flags, func(t *testing.T) {
			t.Setenv("GOFLAGS", flags)
			for _, forced := range []bool{false, true} {
				plan := runners.TestPlan{Forced: forced}
				if output, passed, err := runners.Test(ctx(), dir, plan); err == nil || !strings.Contains(err.Error(), "GOFLAGS") {
					t.Errorf("forced %v: got passed=%v, %v\n%s", forced, passed, err, output)
				}
				if output, passed, _, err := runners.TestAndMeasure(ctx(), dir, nil, plan); err == nil || !strings.Contains(err.Error(), "GOFLAGS") {
					t.Errorf("forced %v, measured: got passed=%v, %v\n%s", forced, passed, err, output)
				}
			}
		})
	}
}
