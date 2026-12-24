package runners

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
)

// slowTimings are the packages of one run: one far under a third of the default 600 s limit, one
// at 241.5 s (40%, the package that nearly failed in issue 122) and one under.
func slowTimings() Timings {
	return Timings{Packages: []Timing{{"ex.com/under", 199}, {"ex.com/slow", 241.5}, {"ex.com/quick", 20}}}
}

func TestOverShareListsThePackagesOverAThirdOfTheLimitLongestFirst(t *testing.T) {
	timings := Timings{Packages: []Timing{{"a", 199}, {"b", 201}, {"c", 450}, {"d", 20}, {"e", 200}}}
	var names []string
	for _, timing := range timings.OverShare(600 * time.Second) {
		names = append(names, timing.Name)
	}
	if want := []string{"c", "b"}; !slices.Equal(names, want) {
		t.Errorf("got %v, want %v: over a third of 600 s is strictly more than 200 s, longest first", names, want)
	}
}

// Report mode, the default, prints the package, its seconds, the limit and the percent, and
// never fails the run.
func TestASlowPackageInReportModeIsPrintedAndNeverFails(t *testing.T) {
	for _, mode := range []config.SlowMode{"", config.SlowReport} {
		var out bytes.Buffer
		blocked, err := TestPlan{Report: &out, SlowMode: mode}.judgeTime(slowTimings())
		if err != nil || blocked != "" {
			t.Fatalf("mode %q: got blocked %q, err %v; report mode never fails", mode, blocked, err)
		}
		for _, want := range []string{"ex.com/slow", "241.5s", "40%", "600s", "go's default"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("mode %q: the report lacks %q:\n%s", mode, want, out.String())
			}
		}
		for _, unwanted := range []string{"ex.com/under", "ex.com/quick"} {
			if strings.Contains(out.String(), unwanted) {
				t.Errorf("mode %q: %s is not over the share and must not be named:\n%s", mode, unwanted, out.String())
			}
		}
	}
}

// Block mode fails the run and says what happened and the two ways out.
func TestASlowPackageInBlockModeFailsAndNamesTheWaysOut(t *testing.T) {
	blocked, err := TestPlan{SlowMode: config.SlowBlock}.judgeTime(slowTimings())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ex.com/slow", "241.5s", "40%", "600s", "go's default", "split the package", "test.timeout"} {
		if !strings.Contains(blocked, want) {
			t.Errorf("the failure lacks %q:\n%s", want, blocked)
		}
	}
	if strings.Contains(blocked, "ex.com/under") {
		t.Errorf("a package under the share is named:\n%s", blocked)
	}
}

func TestNothingOverTheShareSaysNothingInEitherMode(t *testing.T) {
	quiet := Timings{Packages: []Timing{{"a", 199}, {"b", 20}}}
	for _, mode := range []config.SlowMode{config.SlowReport, config.SlowBlock} {
		var out bytes.Buffer
		blocked, err := TestPlan{Report: &out, SlowMode: mode}.judgeTime(quiet)
		if err != nil || blocked != "" || out.Len() != 0 {
			t.Errorf("mode %q: got blocked %q, err %v, report %q; want nothing", mode, blocked, err, out.String())
		}
	}
}

// The limit is test.timeout when the plan has one, else Go's 600 s, and the line says which.
func TestTheShareIsAThirdOfTheLimitInEffect(t *testing.T) {
	timings := Timings{Packages: []Timing{{"ex.com/heavy", 700}, {"ex.com/mid", 241.5}}}
	var out bytes.Buffer
	if blocked, err := (TestPlan{Report: &out, Timeout: "30m"}).judgeTime(timings); err != nil || blocked != "" {
		t.Fatalf("got blocked %q, err %v", blocked, err)
	}
	for _, want := range []string{"ex.com/heavy", "700.0s", "1800s", "test.timeout"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the report lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "ex.com/mid") {
		t.Errorf("241.5 s is under a third of 1800 s and must not be named:\n%s", out.String())
	}
}

func TestAnUnreadableTimeoutIsAnErrorNotAGuess(t *testing.T) {
	if _, err := (TestPlan{Timeout: "soon"}).judgeTime(slowTimings()); err == nil {
		t.Error("a timeout that is no duration gave no error")
	}
}

func TestAReportModeRunWithNowhereToWriteStillJudges(t *testing.T) {
	if blocked, err := (TestPlan{}).judgeTime(slowTimings()); err != nil || blocked != "" {
		t.Errorf("got blocked %q, err %v", blocked, err)
	}
	if blocked, err := (TestPlan{SlowMode: config.SlowBlock}).judgeTime(slowTimings()); err != nil || blocked == "" {
		t.Errorf("block mode with no report writer gave blocked %q, err %v", blocked, err)
	}
}
