package godeps_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/godeps"
)

const goMod = `module example.com/app

go 1.26

require (
	example.com/direct v1.2.3
	example.com/indirect v0.4.0 // indirect
	example.com/pseudo v0.0.0-20260101000000-0123456789ab
)

replace example.com/direct => ../direct
`

func parse(t *testing.T, text string) godeps.Allowlist {
	t.Helper()
	allow, err := godeps.Parse(text)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return allow
}

func rules(findings []godeps.Finding) []string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Rule
	}
	return out
}

func TestParseReadsEveryKind(t *testing.T) {
	allow := parse(t, "# a comment\n\nmodule\texample.com/direct\tthe thing\npseudo\texample.com/pseudo\tno tag exists\nreplace\texample.com/direct\ta local checkout\nkeepout\texample.com/direct\t./cmd/small\tthe small command stays free of it\n")
	if got := len(allow.Rows); got != 4 {
		t.Fatalf("want 4 rows, got %d", got)
	}
	last := allow.Rows[3]
	if last.Kind != godeps.KindKeepout || last.Package != "./cmd/small" || last.Reason == "" || last.Line != 6 {
		t.Fatalf("keepout row: %+v", last)
	}
}

func TestParseRefusesWhatItCannotRead(t *testing.T) {
	cases := map[string]string{
		"too few fields":        "module\texample.com/direct\n",
		"unknown kind":          "vendor\texample.com/direct\twhy\n",
		"empty reason":          "module\texample.com/direct\t \n",
		"duplicate row":         "module\texample.com/direct\ta\nmodule\texample.com/direct\tb\n",
		"keepout, no module":    "keepout\texample.com/direct\t./cmd/small\twhy\n",
		"keepout, bad package":  "module\texample.com/direct\ta\nkeepout\texample.com/direct\tcmd/small\twhy\n",
		"keepout, escapes":      "module\texample.com/direct\ta\nkeepout\texample.com/direct\t./a/../../x\twhy\n",
		"keepout, three fields": "module\texample.com/direct\ta\nkeepout\texample.com/direct\twhy\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := godeps.Parse(text); err == nil {
				t.Fatal("want an error")
			}
		})
	}
}

func TestParseNamesTheLineOfAnError(t *testing.T) {
	_, err := godeps.Parse("module\texample.com/direct\ta\nbogus\tx\ty\n")
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("want an error naming line 2, got %v", err)
	}
}

func TestJudgePassesWhenEveryRequirementIsListed(t *testing.T) {
	allow := parse(t, "module\texample.com/direct\ta\nmodule\texample.com/indirect\tb\nmodule\texample.com/pseudo\tc\npseudo\texample.com/pseudo\td\nreplace\texample.com/direct\te\n")
	findings, err := godeps.Judge([]byte(goMod), allow)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("want none, got %v", findings)
	}
}

func TestJudgeFindsEachClassOfDefect(t *testing.T) {
	allow := parse(t, "module\texample.com/direct\ta\nmodule\texample.com/gone\tb\n")
	findings, err := godeps.Judge([]byte(goMod), allow)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{
		builtin.GoDepsUnlisted: 2, // indirect and pseudo are required, not listed
		builtin.GoDepsPseudo:   1, // the pseudo-version has no pseudo row
		builtin.GoDepsReplace:  1, // the replace directive has no row
		builtin.GoDepsStale:    1, // gone is listed, not required
	}
	got := map[string]int{}
	for _, f := range findings {
		got[f.Rule]++
	}
	for rule, n := range want {
		if got[rule] != n {
			t.Errorf("%s: want %d, got %d (%v)", rule, n, got[rule], rules(findings))
		}
	}
	if len(findings) != 5 {
		t.Errorf("want 5 findings, got %d: %v", len(findings), findings)
	}
}

func TestJudgeLocatesAStaleRowAtItsLine(t *testing.T) {
	allow := parse(t, "module\texample.com/direct\ta\nmodule\texample.com/indirect\tb\nmodule\texample.com/pseudo\tc\npseudo\texample.com/pseudo\td\nreplace\texample.com/direct\te\n# stale below\nmodule\texample.com/gone\tf\n")
	findings, err := godeps.Judge([]byte(goMod), allow)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Rule != builtin.GoDepsStale || findings[0].Line != 7 {
		t.Fatalf("want one stale finding at line 7, got %+v", findings)
	}
}

func TestJudgeRefusesAGoModItCannotParse(t *testing.T) {
	if _, err := godeps.Judge([]byte("module\nnot a go.mod ("), parse(t, "")); err == nil {
		t.Fatal("want an error")
	}
}

func TestKeepoutsAreTheKeepoutRows(t *testing.T) {
	allow := parse(t, "module\texample.com/direct\ta\nkeepout\texample.com/direct\t./cmd/small\tb\n")
	rows := allow.Keepouts()
	if len(rows) != 1 || rows[0].Package != "./cmd/small" {
		t.Fatalf("got %+v", rows)
	}
}
