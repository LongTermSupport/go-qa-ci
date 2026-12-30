package ci_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	release = "v1.2.3"
	// The release a go.mod names may be a pseudo-version, whose last part starts the commit.
	pseudoOfA = "v1.2.4-0.20260102030405-aaaaaaaaaaaa"
	pseudoOfB = "v1.2.4-0.20260102030405-bbbbbbbbbbbb"
	pseudoCut = "v1.2.4-0.20260102030405-aaaaaaa"

	ciWorkflow = ".github/workflows/ci.yml"
)

// requiring is a go.mod that requires go-qa-ci at version; the require is on line 5.
func requiring(version string) string {
	return "module example.test/qa\n\ngo 1.26\n\nrequire github.com/LongTermSupport/go-qa-ci " + version + "\n"
}

const ownRepository = "https://github.com/LongTermSupport/go-qa-ci"

// origin is a module cache's .info file for version, fetched from ref of the repository at url.
func origin(version, url, hash, ref string) string {
	return `{"Version":"` + version + `","Origin":{"VCS":"git","URL":"` + url + `","Hash":"` + hash +
		`","Ref":"` + ref + `"}}`
}

// tagged is the .info file of a release fetched from its own tag.
func tagged(version, hash string) string {
	return origin(version, ownRepository, hash, "refs/tags/"+version)
}

// blockRequiring is a go.mod whose require block names go-qa-ci at version on line 7.
func blockRequiring(version string) string {
	return "module example.test/qa\n\ngo 1.26\n\nrequire (\n\texample.test/other v1.0.0\n" +
		"\tgithub.com/LongTermSupport/go-qa-ci " + version + " // indirect\n)\n"
}

// moduleCache makes GOMODCACHE a directory that holds the .info file of each version of infos.
func moduleCache(t *testing.T, infos map[string]string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "cache", "download", "github.com", "!long!term!support", "go-qa-ci", "@v")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for version, info := range infos {
		if err := os.WriteFile(filepath.Join(dir, version+".info"), []byte(info), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("GOMODCACHE", root)
}

// assertCompared fails unless the scan found nothing and left nothing unchecked.
func assertCompared(t *testing.T, files map[string]string) {
	t.Helper()
	found, unchecked := scanPinsRaw(t, files)
	if len(found) != 0 || len(unchecked) != 0 {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}

// assertRefused fails unless the scan has exactly one finding, which starts at place and names
// every one of wants.
func assertRefused(t *testing.T, files map[string]string, place string, wants ...string) {
	t.Helper()
	found, _ := scanPinsRaw(t, files)
	if len(found) != 1 || !strings.HasPrefix(found[0], place+": ") {
		t.Fatalf("found %v, want one at %s", found, place)
	}
	for _, want := range wants {
		if !strings.Contains(found[0], want) {
			t.Errorf("%q does not name %q", found[0], want)
		}
	}
}

// assertNotCompared fails unless the scan passes and says, naming the file and the reason, that
// it did not compare.
func assertNotCompared(t *testing.T, files map[string]string, file, reason string) {
	t.Helper()
	found, unchecked := scanPinsRaw(t, files)
	if len(found) != 0 {
		t.Fatalf("found %v", found)
	}
	if len(unchecked) != 1 || !strings.HasPrefix(unchecked[0], "not checked: "+file+":") ||
		!strings.Contains(unchecked[0], "is not compared") || !strings.Contains(unchecked[0], reason) {
		t.Fatalf("not checked %v, want one line for %s naming %q", unchecked, file, reason)
	}
}

func TestAReleaseOfTheNamedCommitPassesAndIsNotListedAsUnchecked(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaA)})
	assertCompared(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": requiring(release)})
}

func TestAPseudoVersionOfTheNamedCommitPasses(t *testing.T) {
	moduleCache(t, nil)
	assertCompared(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(pseudoOfA)})
}

func TestAReleaseOfAnotherCommitIsRefusedNamingTheReleaseBothCommitsAndTheLine(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaB)})
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": requiring(release)},
		"qa/go.mod:5", release, shaA, shaB)
}

func TestANestedGoModThatDiffersIsRefusedWhileTheRootOneAgrees(t *testing.T) {
	moduleCache(t, map[string]string{
		release:  tagged(release, shaA),
		"v1.2.2": tagged("v1.2.2", shaB),
	})
	assertRefused(t, map[string]string{
		ciWorkflow:  gate(shaA),
		"go.mod":    requiring(release),
		"qa/go.mod": requiring("v1.2.2"),
	}, "qa/go.mod:5", "v1.2.2", shaA, shaB)
}

func TestTheSecondOfTwoGoModsThatDifferIsRefused(t *testing.T) {
	moduleCache(t, map[string]string{
		release:  tagged(release, shaA),
		"v1.2.4": tagged("v1.2.4", shaB),
	})
	assertRefused(t, map[string]string{
		ciWorkflow:     gate(shaA),
		"one/go.mod":   requiring(release),
		"other/go.mod": requiring("v1.2.4"),
	}, "other/go.mod:5", "v1.2.4", shaA, shaB)
}

func TestAPseudoVersionOfAnotherCommitIsRefused(t *testing.T) {
	moduleCache(t, nil)
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(pseudoOfB)},
		"go.mod:5", pseudoOfB, shaA)
}

func TestAPseudoVersionWithAShortenedCommitIsRefused(t *testing.T) {
	moduleCache(t, nil)
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(pseudoCut)},
		"go.mod:5", pseudoCut, shaA)
}

func TestACacheEntryFetchedFromAnotherTagIsRefused(t *testing.T) {
	moduleCache(t, map[string]string{release: origin(release, ownRepository, shaA, "refs/tags/v1.2.2")})
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(release)},
		"go.mod:5", release, "refs/tags/v1.2.2")
}

// An entry may record the commit and no ref; the commit is still compared.
func TestAnEntryWithoutARefOfTheNamedCommitPasses(t *testing.T) {
	moduleCache(t, map[string]string{release: origin(release, ownRepository, shaA, "")})
	assertCompared(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(release)})
}

func TestAnEntryWithoutARefOfAnotherCommitIsRefused(t *testing.T) {
	moduleCache(t, map[string]string{release: origin(release, ownRepository, shaB, "")})
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(release)},
		"go.mod:5", release, shaA, shaB)
}

// A release fetched by a branch records that branch as its ref, which names no other release.
func TestAnEntryFetchedByABranchOfTheNamedCommitPasses(t *testing.T) {
	moduleCache(t, map[string]string{release: origin(release, ownRepository, shaA, "refs/heads/main")})
	assertCompared(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(release)})
}

func TestAnEntryFetchedByABranchOfAnotherCommitIsRefused(t *testing.T) {
	moduleCache(t, map[string]string{release: origin(release, ownRepository, shaB, "refs/heads/main")})
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": requiring(release)},
		"go.mod:5", release, shaA, shaB)
}

func TestAReleaseWithoutACacheEntryIsNamedAsNotCompared(t *testing.T) {
	moduleCache(t, nil)
	assertNotCompared(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": requiring(release)},
		"qa/go.mod", "no entry")
}

func TestACacheEntryWithoutACommitIsNamedAsNotCompared(t *testing.T) {
	moduleCache(t, map[string]string{release: `{"Version":"` + release + `"}`})
	assertNotCompared(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": requiring(release)},
		"qa/go.mod", "no commit")
}

func TestAReplacedModuleIsNamedAsNotCompared(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaB)})
	replaced := requiring(release) + "\nreplace github.com/LongTermSupport/go-qa-ci => ../go-qa-ci\n"
	assertNotCompared(t, map[string]string{ciWorkflow: gate(shaA), "go.mod": replaced},
		"go.mod", "replace")
}

func TestARequireInABlockOfTheNamedCommitPasses(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaA)})
	assertCompared(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": blockRequiring(release)})
}

func TestARequireInABlockOfAnotherCommitIsRefusedAtItsLine(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaB)})
	assertRefused(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": blockRequiring(release)},
		"qa/go.mod:7", release, shaA, shaB)
}

func TestAnEntryFromAnotherRepositoryIsNamedAsNotCompared(t *testing.T) {
	moduleCache(t, map[string]string{
		release: origin(release, "https://example.test/fork/go-qa-ci", shaB, "refs/tags/"+release),
	})
	assertNotCompared(t, map[string]string{ciWorkflow: gate(shaA), "qa/go.mod": requiring(release)},
		"qa/go.mod", "another repository")
}

// Go builds nothing from a go.mod under testdata or vendor, so what one there requires is not
// this project's release.
func TestAGoModUnderTestdataIsNotJudged(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaA), "v1.2.2": tagged("v1.2.2", shaB)})
	assertCompared(t, map[string]string{
		ciWorkflow:          gate(shaA),
		"qa/go.mod":         requiring(release),
		"testdata/x/go.mod": requiring("v1.2.2"),
	})
}

func TestAGoModUnderVendorIsNotJudged(t *testing.T) {
	moduleCache(t, map[string]string{release: tagged(release, shaA), "v1.2.2": tagged("v1.2.2", shaB)})
	assertCompared(t, map[string]string{
		ciWorkflow:        gate(shaA),
		"qa/go.mod":       requiring(release),
		"vendor/x/go.mod": requiring("v1.2.2"),
	})
}

func TestAGoModWithoutGoQaCISaysNoReleaseIsCompared(t *testing.T) {
	moduleCache(t, nil)
	found, unchecked := scanPinsRaw(t, map[string]string{
		ciWorkflow: gate(shaA),
		"go.mod":   "module example.test/m\n\ngo 1.26\n",
	})
	if len(found) != 0 || len(unchecked) != 1 || unchecked[0] != noRelease {
		t.Fatalf("found %v, not checked %v", found, unchecked)
	}
}
