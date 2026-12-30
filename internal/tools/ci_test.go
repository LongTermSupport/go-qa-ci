package tools_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

const (
	ciCommitA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	ciCommitB  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	ciReusable = "LongTermSupport/go-qa-ci/.github/workflows/"
	// ciCacheDefect is a setup-go step whose cache key matches no file: the module is in sub/ and
	// there is no go.sum at the root.
	ciCacheDefect = "jobs:\n  go:\n    steps:\n      - uses: actions/setup-go@v5\n" +
		"        with:\n          go-version-file: sub/go.mod\n"
)

// ciNoRelease is the line the scan of the pin sites prints when no go.mod has a release to
// compare (noReleaseRequired in internal/ci, which is not exported).
const ciNoRelease = "not checked: no go.mod requires go-qa-ci, so no release is compared"

// ciSites is two workflows that name two commits, so the second place is off by a commit.
func ciSites() map[string]string {
	return map[string]string{
		".github/workflows/ci.yml": "jobs:\n  gate:\n    uses: " + ciReusable + "reusable-go-qa.yml@" +
			ciCommitA + "\n",
		".github/workflows/safety.yml": "jobs:\n  safety:\n    uses: " + ciReusable +
			"reusable-public-safety.yml@" + ciCommitB + "\n",
	}
}

func ciWith(files map[string]string, more map[string]string) map[string]string {
	all := map[string]string{"sub/go.mod": "module m\n", "sub/go.sum": ""}
	for name, text := range files {
		all[name] = text
	}
	for name, text := range more {
		all[name] = text
	}
	return all
}

func runCITool(t *testing.T, files map[string]string) (pipeline.Outcome, string) {
	t.Helper()
	root := depsProject(t, files)
	var stderr bytes.Buffer
	cfg := config.Config{Modules: []string{"sub"}}
	outcome := tools.Executor{Ctx: tools.Context{Root: root, Config: cfg}, Stderr: &stderr}.
		Run(pipeline.Step{Name: "ci"})
	return outcome, stderr.String()
}

// reports is whether stderr holds an error finding of the rule.
func reports(stderr, rule string) bool {
	return strings.Contains(stderr, "error["+rule+"]")
}

func TestTwoPinSitesOffFailTheCIToolAndNameTheFileAndLine(t *testing.T) {
	outcome, stderr := runCITool(t, ciWith(ciSites(), nil))
	if outcome.Kind != pipeline.KindFailed || !reports(stderr, builtin.CIPinSites) ||
		!strings.Contains(stderr, ".github/workflows/safety.yml:3") {
		t.Fatalf("outcome %v, stderr %q", outcome, stderr)
	}
}

func TestAProjectWithASiteAndNoReleasePassesAndPrintsThatNoneIsCompared(t *testing.T) {
	one := map[string]string{".github/workflows/ci.yml": ciSites()[".github/workflows/ci.yml"]}
	outcome, stderr := runCITool(t, ciWith(one, nil))
	if outcome.Kind != pipeline.KindPassed || !strings.Contains(stderr, ciNoRelease) {
		t.Fatalf("outcome %v, stderr %q", outcome, stderr)
	}
}

func TestAReleaseTheModuleCacheDoesNotHoldPassesAndIsPrintedAsNotCompared(t *testing.T) {
	t.Setenv("GOMODCACHE", t.TempDir())
	one := map[string]string{".github/workflows/ci.yml": ciSites()[".github/workflows/ci.yml"]}
	requiring := map[string]string{
		"sub/go.mod": "module m\n\nrequire github.com/LongTermSupport/go-qa-ci v1.2.3\n",
	}
	outcome, stderr := runCITool(t, ciWith(one, requiring))
	if outcome.Kind != pipeline.KindPassed ||
		!strings.Contains(stderr, "not checked: sub/go.mod:3: the release named in go.mod is not compared") ||
		!strings.Contains(stderr, "v1.2.3 has no entry in the module cache") {
		t.Fatalf("outcome %v, stderr %q", outcome, stderr)
	}
}

func TestACacheDefectAndAPinDefectAreBothReportedWithOneFailure(t *testing.T) {
	files := ciWith(ciSites(), map[string]string{".github/workflows/cache.yml": ciCacheDefect})
	outcome, stderr := runCITool(t, files)
	if outcome.Kind != pipeline.KindFailed || !reports(stderr, builtin.CISetupGoCache) ||
		!reports(stderr, builtin.CIPinSites) {
		t.Fatalf("outcome %v, stderr %q", outcome, stderr)
	}
}

// pin: passes before and after. The cache defect alone still fails the tool, and the pin finding
// is not printed for it; the pin defect alone is the first test of this file.
func TestTheCacheDefectAloneStillFailsTheCIToolWithoutAPinFinding(t *testing.T) {
	cacheOnly := ciWith(map[string]string{".github/workflows/cache.yml": ciCacheDefect}, nil)
	outcome, stderr := runCITool(t, cacheOnly)
	if outcome.Kind != pipeline.KindFailed || !reports(stderr, builtin.CISetupGoCache) ||
		strings.Contains(stderr, builtin.CIPinSites) {
		t.Errorf("outcome %v, stderr %q", outcome, stderr)
	}
}
