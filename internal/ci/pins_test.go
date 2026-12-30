package ci_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/ci"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
)

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

	goQaCI = "LongTermSupport/go-qa-ci/.github/workflows/"
)

// gate is a workflow calling the reusable Go gate at ref; its uses: is on line 3.
func gate(ref string) string {
	return "jobs:\n  gate:\n    uses: " + goQaCI + "reusable-go-qa.yml@" + ref + "\n"
}

// safety is a workflow calling the reusable public safety gate at ref with input as its
// go-qa-ci-ref; the uses: is on line 3 and the input on line 5.
func safety(ref, input string) string {
	return "jobs:\n  safety:\n    uses: " + goQaCI + "reusable-public-safety.yml@" + ref + "\n" +
		"    with:\n      go-qa-ci-ref: " + input + "\n"
}

// noRelease is the line that says there is no go.mod whose release could be compared.
const noRelease = "not checked: no go.mod requires go-qa-ci, so no release is compared"

// releaseNotChecked starts the line that says the release named in go.mod was not compared.
const releaseNotChecked = "not checked: the release named in go.mod"

// scanPinsRaw is every finding and every not-checked line of the scan.
func scanPinsRaw(t *testing.T, files map[string]string) (found []string, notChecked []string) {
	t.Helper()
	got, unchecked, err := ci.ScanPins(repo(t, files))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got {
		found = append(found, f.Path+":"+strconv.Itoa(f.Line)+": "+f.Message)
	}
	return found, unchecked
}

// scanPins is the scan without the lines about a release, which the tests of the sites do not
// concern.
func scanPins(t *testing.T, files map[string]string) (found []string, notChecked []string) {
	t.Helper()
	found, unchecked := scanPinsRaw(t, files)
	for _, line := range unchecked {
		if line != noRelease && !strings.HasPrefix(line, releaseNotChecked) {
			notChecked = append(notChecked, line)
		}
	}
	return found, notChecked
}

func TestASiteWithoutAGoModSaysNoReleaseIsCompared(t *testing.T) {
	_, unchecked := scanPinsRaw(t, map[string]string{".github/workflows/ci.yml": gate(shaA)})
	if len(unchecked) != 1 || unchecked[0] != noRelease {
		t.Fatalf("not checked %v", unchecked)
	}
}

// A pin: it passes before and after the release is compared.
func TestNoReleaseLineWithoutASite(t *testing.T) {
	plain := "jobs:\n  go:\n    steps:\n      - uses: actions/checkout@v4\n"
	_, unchecked := scanPinsRaw(t, map[string]string{".github/workflows/ci.yml": plain})
	if len(unchecked) != 0 {
		t.Fatalf("not checked %v", unchecked)
	}
}

func TestPinSitesThatAgreePassAndPrintNothing(t *testing.T) {
	found, unchecked := scanPins(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaA, shaA),
	})
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}

func TestUsesSiteOffByACommitIsRefusedNamingTheFileTheLineAndBothCommits(t *testing.T) {
	found, _ := scanPins(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaB, shaA),
	})
	if len(found) != 1 {
		t.Fatalf("found %v", found)
	}
	for _, want := range []string{".github/workflows/safety.yml:3", shaB, shaA, ".github/workflows/ci.yml"} {
		if !strings.Contains(found[0], want) {
			t.Errorf("%q does not name %q", found[0], want)
		}
	}
}

func TestInputOffIsRefusedNamingTheInput(t *testing.T) {
	found, _ := scanPins(t, map[string]string{
		".github/workflows/safety.yml": safety(shaA, shaB),
	})
	if len(found) != 1 {
		t.Fatalf("found %v", found)
	}
	for _, want := range []string{".github/workflows/safety.yml:5", "go-qa-ci-ref", shaA, shaB} {
		if !strings.Contains(found[0], want) {
			t.Errorf("%q does not name %q", found[0], want)
		}
	}
}

func TestTwoCommitsInOneWorkflowAreRefused(t *testing.T) {
	twoJobs := "jobs:\n  one:\n    uses: " + goQaCI + "reusable-go-qa.yml@" + shaA + "\n" +
		"  two:\n    uses: " + goQaCI + "reusable-cross-build.yml@" + shaB + "\n"
	found, _ := scanPins(t, map[string]string{".github/workflows/ci.yml": twoJobs})
	if len(found) != 1 || !strings.Contains(found[0], shaA) || !strings.Contains(found[0], shaB) {
		t.Fatalf("found %v", found)
	}
}

func TestAStepThatUsesGoQaCIIsASite(t *testing.T) {
	step := "jobs:\n  go:\n    steps:\n      - uses: LongTermSupport/go-qa-ci/action@" + shaB + "\n"
	found, _ := scanPins(t, map[string]string{
		".github/workflows/ci.yml":   gate(shaA),
		".github/workflows/step.yml": step,
	})
	if len(found) != 1 || !strings.Contains(found[0], ".github/workflows/step.yml:4") {
		t.Fatalf("found %v", found)
	}
}

func TestAnotherRepositoryIsNotASite(t *testing.T) {
	other := "jobs:\n  go:\n    steps:\n      - uses: LongTermSupport/actions-qa-ci@" + shaB + "\n"
	found, unchecked := scanPins(t, map[string]string{
		".github/workflows/ci.yml":    gate(shaA),
		".github/workflows/other.yml": other,
	})
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}

func TestAnExpressionIsNotRefusedAndIsNamedAsNotChecked(t *testing.T) {
	found, unchecked := scanPins(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaA, "${{ github.sha }}"),
	})
	if len(found) != 0 {
		t.Fatalf("found %v", found)
	}
	if len(unchecked) != 1 || !strings.Contains(unchecked[0], ".github/workflows/safety.yml") ||
		!strings.Contains(unchecked[0], "go-qa-ci-ref") || !strings.HasPrefix(unchecked[0], "not checked") {
		t.Fatalf("not checked %v", unchecked)
	}
}

func TestALocalWorkflowIsNotRefusedAndIsNamedAsNotChecked(t *testing.T) {
	local := "jobs:\n  gate:\n    uses: ./.github/workflows/reusable-go-qa.yml\n"
	found, unchecked := scanPins(t, map[string]string{
		".github/workflows/ci.yml":    gate(shaA),
		".github/workflows/local.yml": local,
	})
	if len(found) != 0 {
		t.Fatalf("found %v", found)
	}
	if len(unchecked) != 1 || !strings.Contains(unchecked[0], ".github/workflows/local.yml") ||
		!strings.HasPrefix(unchecked[0], "not checked") {
		t.Fatalf("not checked %v", unchecked)
	}
}

func TestABranchOrATagInPlaceOfACommitIsRefused(t *testing.T) {
	for _, ref := range []string{"main", "v0.16.0"} {
		found, _ := scanPins(t, map[string]string{".github/workflows/ci.yml": gate(ref)})
		if len(found) != 1 || !strings.Contains(found[0], "not a commit") || !strings.Contains(found[0], ref) {
			t.Errorf("%s: found %v", ref, found)
		}
	}
}

func TestAShortCommitIsRefusedAndTheFullFormPasses(t *testing.T) {
	found, _ := scanPins(t, map[string]string{".github/workflows/ci.yml": gate(shaA[:7])})
	if len(found) != 1 || !strings.Contains(found[0], "not a commit") {
		t.Fatalf("found %v", found)
	}
	found, unchecked := scanPins(t, map[string]string{".github/workflows/ci.yml": gate(shaA)})
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}

func TestAnExpressionInAUsesIsNotRefusedAndIsNamedAsNotChecked(t *testing.T) {
	found, unchecked := scanPins(t, map[string]string{
		".github/workflows/ci.yml": gate("${{ github.sha }}"),
	})
	if len(found) != 0 {
		t.Fatalf("found %v", found)
	}
	if len(unchecked) != 1 || !strings.Contains(unchecked[0], ".github/workflows/ci.yml:3") ||
		!strings.HasPrefix(unchecked[0], "not checked") {
		t.Fatalf("not checked %v", unchecked)
	}
}

func TestAUsesWithoutAReferenceIsRefused(t *testing.T) {
	bare := "jobs:\n  gate:\n    uses: " + goQaCI + "reusable-go-qa.yml\n"
	found, _ := scanPins(t, map[string]string{".github/workflows/ci.yml": bare})
	if len(found) != 1 || !strings.Contains(found[0], "not a commit") {
		t.Fatalf("found %v", found)
	}
}

func TestTheFirstCommitNamedIsTheFirstWorkflowInNameOrder(t *testing.T) {
	found, _ := scanPins(t, map[string]string{
		".github/workflows/z.yml": gate(shaA),
		".github/workflows/a.yml": gate(shaB),
	})
	if len(found) != 1 || !strings.Contains(found[0], ".github/workflows/z.yml:3") ||
		!strings.Contains(found[0], ".github/workflows/a.yml:3 names "+shaB) {
		t.Fatalf("found %v", found)
	}
}

// The two fix sentences are literals here as they are in the scan: a reworded refusal turns this
// test red on purpose, so the wording of a fix is changed here and there together.
func TestEachRefusalNamesItsFixOnce(t *testing.T) {
	differs, _ := scanPins(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaB, shaA),
	})
	notACommit, _ := scanPins(t, map[string]string{".github/workflows/ci.yml": gate("main")})
	for message, fix := range map[string]string{
		differs[0]:    "move every place that names the go-qa-ci commit to one commit",
		notACommit[0]: "name the full 40-character commit",
	} {
		if n := strings.Count(message, fix); n != 1 {
			t.Errorf("%q holds %q %d times", message, fix, n)
		}
	}
}

func TestAProjectWithoutWorkflowsOrWithoutGoQaCIIsNotJudged(t *testing.T) {
	found, unchecked := scanPins(t, map[string]string{"README.md": "x"})
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
	plain := "jobs:\n  go:\n    steps:\n      - uses: actions/checkout@v4\n"
	found, unchecked = scanPins(t, map[string]string{".github/workflows/ci.yml": plain})
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}

const pinSitesRule = "gqaci.ci.pin-sites"

// findingsOf is the findings of the scan, with the rule each carries.
func findingsOf(t *testing.T, files map[string]string) []finding.Finding {
	t.Helper()
	got, _, err := ci.ScanPins(repo(t, files))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAnOffByACommitFindingCarriesThePinSitesRule(t *testing.T) {
	got := findingsOf(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaB, shaA),
	})
	if len(got) != 1 || got[0].Rule != pinSitesRule {
		t.Fatalf("findings %+v, want one with rule %q", got, pinSitesRule)
	}
}

func TestANotACommitFindingCarriesThePinSitesRule(t *testing.T) {
	got := findingsOf(t, map[string]string{".github/workflows/ci.yml": gate("main")})
	if len(got) != 1 || got[0].Rule != pinSitesRule {
		t.Fatalf("findings %+v, want one with rule %q", got, pinSitesRule)
	}
}

// One scan that holds both kinds of finding the scan builds: no finding of it leaves without the
// rule, whatever kind it is.
func TestEveryFindingOfAScanHoldingEveryKindCarriesThePinSitesRule(t *testing.T) {
	got := findingsOf(t, map[string]string{
		".github/workflows/ci.yml":     gate(shaA),
		".github/workflows/safety.yml": safety(shaB, "main"),
	})
	if len(got) < 2 {
		t.Fatalf("findings %+v, want one of each kind", got)
	}
	for _, f := range got {
		if f.Rule != pinSitesRule {
			t.Errorf("finding %s:%d carries rule %q, want %q", f.Path, f.Line, f.Rule, pinSitesRule)
		}
	}
}
