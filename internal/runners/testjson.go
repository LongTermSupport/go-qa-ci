package runners

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// slowestShown is how many packages and tests the timing report lists.
const slowestShown = 10

// testEvent is the part of a `go test -json` event the gate reads.
type testEvent struct {
	Action  string
	Package string
	Test    string
	Elapsed float64
	Output  string
}

// Timing is the wall time of one package or test.
type Timing struct {
	Name    string
	Elapsed float64
}

// Timings are the elapsed times of the packages and tests a go test run finished.
type Timings struct {
	Packages []Timing
	Tests    []Timing
	// TimedOut is the packages whose test binary ran into go test's -timeout.
	TimedOut []TimeOut
}

// TimeOut is a package whose test binary ran out of time, and the limit its panic states: the one in
// force, wherever it was set.
type TimeOut struct {
	Name  string
	Limit string
}

// timeoutPanic is how the test binary's output starts when -timeout runs out; the limit follows.
const timeoutPanic = "panic: test timed out after "

// Parsed is a go test -json stream read back: the plain text, the timings and the statement
// coverage each package reported.
type Parsed struct {
	Text    string
	Timings Timings
	// Coverage is the percentage of statements covered, by package import path, for every package
	// go test gave a figure. A package with statements and no test file is at 0; a package with no
	// statement has no figure and is not in the map.
	Coverage map[string]float64
}

// ParseTestJSON turns the stdout of `go test -json` into the plain text go test would have
// printed (the output events, in order; a line that is not an event is kept as it is) and the
// timings of every package and test that passed or failed.
func ParseTestJSON(stdout string) Parsed {
	var timings Timings
	var plain strings.Builder
	coverage := map[string]float64{}
	for line := range strings.Lines(stdout) {
		var event testEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil || event.Action == "" {
			plain.WriteString(line)
			continue
		}
		switch event.Action {
		case "output":
			plain.WriteString(event.Output)
			if figure, found := coverageFigure(event); found {
				coverage[event.Package] = figure
			}
			if limit, found := strings.CutPrefix(event.Output, timeoutPanic); found {
				timings.TimedOut = append(timings.TimedOut, TimeOut{event.Package, strings.TrimSpace(limit)})
			}
		case "pass", "fail":
			if event.Test == "" {
				timings.Packages = append(timings.Packages, Timing{event.Package, event.Elapsed})
			} else {
				timings.Tests = append(timings.Tests, Timing{event.Package + "." + event.Test, event.Elapsed})
			}
		}
	}
	return Parsed{Text: plain.String(), Timings: timings, Coverage: coverage}
}

// coverageLine is the figure go test prints for a package it measured; a package with no
// statement prints none.
var coverageLine = regexp.MustCompile(`coverage: (\d+(?:\.\d+)?)% of statements`)

// coverageFigure is the statement coverage a package-level output event states, if it states one.
func coverageFigure(event testEvent) (float64, bool) {
	if event.Test != "" {
		return 0, false
	}
	match := coverageLine.FindStringSubmatch(event.Output)
	if match == nil {
		return 0, false
	}
	figure, err := strconv.ParseFloat(match[1], 64)
	return figure, err == nil
}

// add appends the timings of another batch.
func (t *Timings) add(other Timings) {
	t.Packages = append(t.Packages, other.Packages...)
	t.Tests = append(t.Tests, other.Tests...)
	t.TimedOut = append(t.TimedOut, other.TimedOut...)
}

// Slowest renders the limit slowest packages and tests, longest first; it is empty when nothing
// was timed.
func (t Timings) Slowest(limit int) string {
	if len(t.Packages) == 0 && len(t.Tests) == 0 {
		return ""
	}
	var out strings.Builder
	list := func(title string, timings []Timing) {
		sorted := append([]Timing(nil), timings...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Elapsed > sorted[j].Elapsed })
		fmt.Fprintf(&out, "go-qa: test: %d slowest %s\n", min(limit, len(sorted)), title)
		for _, timing := range sorted[:min(limit, len(sorted))] {
			fmt.Fprintf(&out, "  %8.2fs  %s\n", timing.Elapsed, timing.Name)
		}
	}
	list("packages", t.Packages)
	list("tests", t.Tests)
	return out.String()
}
