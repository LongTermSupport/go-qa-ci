package runners

import (
	"context"
	"maps"
	"strings"
)

// MeasurePackages is the statement coverage of each package on its own: the package's own tests,
// counting the package's own statements only, so a test of another package that happens to reach
// its code does not count for it (the whole-suite figure of MeasureCoverage lets it). measured
// names the packages to measure; none means the packages the plan runs. The figures are those
// ParseTestJSON reads: a package with statements and no test is at 0, and a package with no
// statement has none. The race detector is left off, since coverage does not depend on it. Tests
// that did not pass are a TestsFailedError, since nothing was measured.
func MeasurePackages(ctx context.Context, dir string, measured []string, plan TestPlan) (map[string]float64, error) {
	if !plan.Forced {
		if err := cacheDefeated(ctx, dir); err != nil {
			return nil, err
		}
	}
	batches := plan.batches()
	if len(measured) > 0 {
		batches = []Batch{{Packages: measured}}
	}
	figures := map[string]float64{}
	var combined strings.Builder
	passed := true
	for _, b := range batches {
		own := Batch{Packages: b.Packages}
		out, err := Capture(ctx, dir, goBinary, plan.args(own, "-cover")...)
		if err != nil {
			return nil, err
		}
		parsed := ParseTestJSON(out.Stdout)
		combined.WriteString(parsed.Text + out.Stderr)
		maps.Copy(figures, parsed.Coverage)
		passed = passed && out.Code == 0
	}
	if !passed {
		return nil, &TestsFailedError{Output: combined.String()}
	}
	return figures, nil
}
