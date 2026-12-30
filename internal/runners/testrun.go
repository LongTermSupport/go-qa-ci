package runners

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/gotest"
)

// AllPackages is the pattern for every package of a module.
const AllPackages = "./..."

// orAll is the package patterns to run, or every package when none are given.
func orAll(patterns []string) []string {
	if len(patterns) == 0 {
		return []string{AllPackages}
	}
	return patterns
}

// Batch is the packages one go test invocation runs, and whether it runs them under the race
// detector.
type Batch struct {
	// Packages are the package patterns; none means every package of the module.
	Packages []string
	// Race builds the tests with the race detector.
	Race bool
}

// TestPlan is how the gate runs a module's tests: one go test invocation per batch, in order.
//
// By default the run is cacheable: Go answers a test whose inputs (its package and every
// dependency, the files it opened inside the module, the environment variables it read, the flags)
// did not change from its test cache instead of running it again. Forced runs every test again,
// uncached and in random order (-shuffle=on -count=1), for a run that wants a fresh verdict, such
// as a nightly one. go treats -shuffle as uncacheable, so random order belongs to a forced run.
type TestPlan struct {
	// Batches are the invocations; none means every package under the race detector.
	Batches []Batch
	// Forced reruns every test, uncached and shuffled.
	Forced bool
	// Timeout, when not empty, is go test's -timeout for every batch (a Go duration such as 30m);
	// empty leaves go's own default of 10 minutes.
	Timeout string
	// PackageParallelism, when positive, is go test's -p for every batch; 0 leaves go's default.
	PackageParallelism int
	// TestParallelism, when positive, is go test's -parallel for every batch; 0 leaves go's default.
	TestParallelism int
	// Report, when set, receives the slowest packages and tests once every batch has run.
	Report io.Writer
	// SlowMode is what a package over a third of the time limit means: report (the default) or block.
	SlowMode config.SlowMode
	// ProfileOut, when set, is where a measured run keeps its merged coverage profile, for a later
	// step that merges the profiles of several runs (a sharded run).
	ProfileOut string
}

// forcedFlags rerun every test, in random order. Either one alone already defeats the test cache.
var forcedFlags = []string{"-shuffle=on", "-count=1"}

// refuseGOFLAGS fails a run whose GOFLAGS (from go env, so `go env -w` counts) would make its
// verdict untrue: a flag that leaves tests unrun, in any run, and in a cacheable one a flag that
// reruns every test, since that run would claim to use the cache and silently not.
func refuseGOFLAGS(ctx context.Context, dir string, forced bool) error {
	out, err := Capture(ctx, dir, goBinary, "env", "GOFLAGS")
	if err != nil {
		return err
	}
	if out.Code != 0 {
		return fmt.Errorf("go env GOFLAGS exited %d: %s", out.Code, strings.TrimSpace(out.Combined()))
	}
	flags := strings.Fields(out.Stdout)
	if flag, found := gotest.UnrunFlag(flags); found {
		return fmt.Errorf("GOFLAGS holds %s, which can leave tests unrun while go test still passes; "+
			"remove it from GOFLAGS (and from `go env -w`)", flag)
	}
	if flag, found := gotest.RerunFlag(flags); found && !forced {
		return fmt.Errorf("GOFLAGS holds %s, which makes go rerun every test the cache already holds; "+
			"remove it from GOFLAGS (and from `go env -w`), and use --no-cache or test.cache = false for a forced run", flag)
	}
	return nil
}

// batches is the plan's invocations, defaulting to every package under the race detector.
func (p TestPlan) batches() []Batch {
	if len(p.Batches) == 0 {
		return []Batch{{Race: true}}
	}
	return p.Batches
}

// args is the go command line of one batch, with extra flags (coverage) before the packages.
func (p TestPlan) args(b Batch, extra ...string) []string {
	args := []string{"test", "-json"}
	if b.Race {
		args = append(args, "-race")
	}
	if p.Forced {
		args = append(args, forcedFlags...)
	}
	if p.Timeout != "" {
		args = append(args, "-timeout", p.Timeout)
	}
	if p.PackageParallelism > 0 {
		args = append(args, "-p", strconv.Itoa(p.PackageParallelism))
	}
	if p.TestParallelism > 0 {
		args = append(args, "-parallel", strconv.Itoa(p.TestParallelism))
	}
	return slices.Concat(args, extra, orAll(b.Packages))
}

// Test runs the module's tests in dir as the plan says. passed is false when a test failed or the
// code did not build in any batch; output is everything go test printed, batch after batch.
//
// A failing batch does not stop the next: a single go test invocation reports every failing
// package rather than the first, and the batches keep that, so one run names the broken changed
// package and the importers it broke together. The later batch is the cheap one (no race
// detector, cached where unchanged), so continuing costs little.
func Test(ctx context.Context, dir string, plan TestPlan) (output string, passed bool, err error) {
	if err = refuseGOFLAGS(ctx, dir, plan.Forced); err != nil {
		return "", false, err
	}
	var combined strings.Builder
	var timings Timings
	passed = true
	for _, b := range plan.batches() {
		out, err := Capture(ctx, dir, goBinary, plan.args(b)...)
		if err != nil {
			return "", false, err
		}
		parsed := ParseTestJSON(out.Stdout)
		combined.WriteString(parsed.Text + out.Stderr)
		timings.add(parsed.Timings)
		passed = passed && out.Code == 0
	}
	passed, err = plan.finish(timings, &combined, passed)
	if err != nil {
		return "", false, err
	}
	return combined.String(), passed, nil
}

// finish reports the run's timings and judges its slow packages: in block mode a package over a
// third of the limit fails the run, and the reason is appended to the output.
func (p TestPlan) finish(timings Timings, output *strings.Builder, passed bool) (bool, error) {
	if err := p.report(timings); err != nil {
		return false, err
	}
	explained, err := p.explainTimeouts(timings)
	if err != nil {
		return false, err
	}
	output.WriteString(explained)
	blocked, err := p.judgeTime(timings)
	if err != nil {
		return false, err
	}
	if blocked != "" {
		output.WriteString(blocked)
		return false, nil
	}
	return passed, nil
}

// report writes the slowest packages and tests of the run to the plan's Report, if it has one.
func (p TestPlan) report(timings Timings) error {
	if p.Report == nil {
		return nil
	}
	if _, err := io.WriteString(p.Report, timings.Slowest(slowestShown)); err != nil {
		return fmt.Errorf("writing the test timings: %w", err)
	}
	return nil
}
