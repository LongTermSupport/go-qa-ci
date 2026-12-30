package runners

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
)

// slowShareDivisor makes the share a third: a package is slow when its time is over a third of the
// go test limit in effect. The share is chosen from a measured load factor, not a round number:
// the same package ran in 132 s and 241 s alone and hit 600 s inside a loaded gate, so a package
// that needs more than a third of the limit alone can time out on a loaded machine (issue 122).
const slowShareDivisor = 3

// DefaultTestTimeout is go test's own -timeout, the limit when the plan sets none.
const DefaultTestTimeout = 10 * time.Minute

// OverShare is the packages whose time is over a third of limit, longest first. A package at exactly
// a third is not over it.
func (t Timings) OverShare(limit time.Duration) []Timing {
	share := limit.Seconds() / slowShareDivisor
	var over []Timing
	for _, timing := range t.Packages {
		if timing.Elapsed > share {
			over = append(over, timing)
		}
	}
	sort.SliceStable(over, func(i, j int) bool { return over[i].Elapsed > over[j].Elapsed })
	return over
}

// limit is the go test -timeout in effect and where it came from: test.timeout when the plan has
// one, else go's own default. It reads the same string go test is given, so the two cannot differ.
func (p TestPlan) limit() (limit time.Duration, source string, err error) {
	if p.Timeout == "" {
		return DefaultTestTimeout, "go's default", nil
	}
	limit, err = time.ParseDuration(p.Timeout)
	if err != nil || limit <= 0 {
		return 0, "", fmt.Errorf("test.timeout %q is not a positive Go duration", p.Timeout)
	}
	return limit, "test.timeout", nil
}

// explainTimeouts says of each package that ran into the limit that the limit is the package's: go
// test names only the test that was running then, so the failure reads as that test hanging.
func (p TestPlan) explainTimeouts(timings Timings) (string, error) {
	if len(timings.TimedOut) == 0 {
		return "", nil
	}
	limit, source, err := p.limit()
	if err != nil {
		return "", err
	}
	var lines strings.Builder
	for _, name := range timings.TimedOut {
		fmt.Fprintf(&lines, "%s hit the %s go test limit (%s), which covers all of its tests together: the test "+
			"named above is only the one running when it ran out. Split the package, or raise test.timeout with "+
			"the reason beside it\n", name, limit, source)
	}
	return lines.String(), nil
}

// judgeTime says what the run's package times mean for the limit in effect. The times are the ones
// ParseTestJSON reads from go test's own events, the same source as the slowest-packages report
// (issue 16); there is no second timer. In report mode, the default, each package over the share is
// written to the plan's Report and the run is not failed (blocked is empty). In block mode blocked
// is the failure text, naming each package and the two ways out; the caller fails the run with it.
func (p TestPlan) judgeTime(timings Timings) (blocked string, err error) {
	limit, source, err := p.limit()
	if err != nil {
		return "", err
	}
	over := timings.OverShare(limit)
	if len(over) == 0 {
		return "", nil
	}
	var lines strings.Builder
	for _, timing := range over {
		fmt.Fprintf(&lines, "%s took %.1fs, %.0f%% of the %.0fs limit (%s): over a third of it\n",
			timing.Name, timing.Elapsed, 100*timing.Elapsed/limit.Seconds(), limit.Seconds(), source)
	}
	if p.SlowMode == config.SlowBlock {
		return lines.String() + "a package this near the limit times out on a loaded machine: split the package " +
			"so each part runs well under it, or raise test.timeout with the reason beside it\n", nil
	}
	if p.Report == nil {
		return "", nil
	}
	for line := range strings.Lines(lines.String()) {
		if _, err = io.WriteString(p.Report, "note[test]: "+line); err != nil {
			return "", fmt.Errorf("writing the slow package note: %w", err)
		}
	}
	return "", nil
}
