package runners_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// realEvents are the output events go test -json -cover printed for three packages: one with
// statements and a test that reaches half of them, one with statements and no test file, and one
// with no statement at all.
const realEvents = `{"Time":"2026-12-26T04:20:50.9233823Z","Action":"output","Package":"example.invalid/m/empty","Output":"?   \texample.invalid/m/empty\t[no test files]\n"}
{"Time":"2026-12-26T04:20:51.392396169Z","Action":"output","Package":"example.invalid/m/part","Output":"PASS\n","OutputType":"frame"}
{"Time":"2026-12-26T04:20:51.394131819Z","Action":"output","Package":"example.invalid/m/part","Output":"coverage: 50.0% of statements\n"}
{"Time":"2026-12-26T04:20:51.395407346Z","Action":"output","Package":"example.invalid/m/part","Output":"ok  \texample.invalid/m/part\t0.011s\tcoverage: 50.0% of statements\n"}
{"Time":"2026-12-26T04:20:51.638125366Z","Action":"output","Package":"example.invalid/m/untested","Output":"\texample.invalid/m/untested\t\tcoverage: 0.0% of statements\n"}
`

func TestParseTestJSONReadsEachPackagesOwnCoverage(t *testing.T) {
	got := runners.ParseTestJSON(realEvents).Coverage
	want := map[string]float64{"example.invalid/m/part": 50, "example.invalid/m/untested": 0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A package with statements and no test file is at 0.0 percent, not skipped like a package with no
// statement: it is the commonest package under the floor.
func TestParseTestJSONKeepsAPackageWithStatementsAndNoTestsAtZero(t *testing.T) {
	got := runners.ParseTestJSON(realEvents).Coverage
	if figure, found := got["example.invalid/m/untested"]; !found || figure != 0 {
		t.Errorf("untested package: %v, %v", figure, found)
	}
	if _, found := got["example.invalid/m/empty"]; found {
		t.Error("a package with no statement was given a figure")
	}
}

func TestMeasurePackagesReadsEachPackageOnItsOwn(t *testing.T) {
	dir := module(t, map[string]string{
		"part/part.go":           "package part\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n",
		"part/part_test.go":      "package part\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {\n\tif A() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
		"untested/untested.go":   "package untested\n\nfunc C() int { return 3 }\n",
		"nostatement/nothing.go": "// Package nostatement has no statement.\npackage nostatement\n",
	})
	got, err := runners.MeasurePackages(ctx(), dir, nil, runners.TestPlan{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"example.com/fixture/part": 50, "example.com/fixture/untested": 0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A test of another package that reaches a package's code does not count for that package: the
// figure is the package's own.
func TestMeasurePackagesDoesNotCreditATestOfAnotherPackage(t *testing.T) {
	dir := module(t, map[string]string{
		"low/low.go":        "package low\n\nfunc Low() int { return 1 }\n",
		"high/high.go":      "package high\n\nimport \"example.com/fixture/low\"\n\nfunc High() int { return low.Low() }\n",
		"high/high_test.go": "package high\n\nimport \"testing\"\n\nfunc TestHigh(t *testing.T) {\n\tif High() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
	})
	got, err := runners.MeasurePackages(ctx(), dir, nil, runners.TestPlan{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{"example.com/fixture/high": 100, "example.com/fixture/low": 0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestMeasurePackagesReportsFailingTestsAsSuch(t *testing.T) {
	dir := module(t, map[string]string{
		"f.go":      "package fixture\n\nfunc Used() int { return 1 }\n",
		"f_test.go": "package fixture\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tt.Fatal(\"deliberate failure\")\n}\n",
	})
	_, err := runners.MeasurePackages(ctx(), dir, nil, runners.TestPlan{})
	var failed *runners.TestsFailedError
	if !errors.As(err, &failed) {
		t.Fatalf("got %v, want a TestsFailedError", err)
	}
}
