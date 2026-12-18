package runners_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// -p is not part of go's test-cache key: changing it must not rerun a test whose inputs did not
// change, so a cacheable run stays cacheable (test.cache = true). -parallel IS part of the key
// (checked against go: a different -parallel reruns), so changing test_parallelism reruns once
// and the run is cached again at the new value.
func TestChangingPackageParallelismDoesNotDefeatTheTestCache(t *testing.T) {
	dir := module(t, map[string]string{
		"f.go":      passingSource,
		"f_test.go": "package fixture\n\nimport \"testing\"\n\nfunc TestDouble(t *testing.T) {\n\tif Double(2) != 4 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
	})
	if output, passed, err := runners.Test(ctx(), dir, runners.TestPlan{PackageParallelism: 2, TestParallelism: 4}); err != nil || !passed {
		t.Fatalf("first run: got %q, %v, %v", output, passed, err)
	}
	output, passed, err := runners.Test(ctx(), dir, runners.TestPlan{PackageParallelism: 3, TestParallelism: 4})
	if err != nil || !passed {
		t.Fatalf("second run: got %q, %v, %v", output, passed, err)
	}
	if !strings.Contains(output, "(cached)") {
		t.Errorf("a changed -p reran an unchanged test instead of using the cache:\n%s", output)
	}
	output, passed, err = runners.Test(ctx(), dir, runners.TestPlan{PackageParallelism: 3, TestParallelism: 2})
	if err != nil || !passed {
		t.Fatalf("third run: got %q, %v, %v", output, passed, err)
	}
	if strings.Contains(output, "(cached)") {
		t.Errorf("go treats -parallel as part of the cache key; this changed value should rerun:\n%s", output)
	}
}

// The value in the plan is the one go test receives, even when GOFLAGS holds another: the key is on
// the command line, which go reads after GOFLAGS. The test binary reads its own -test.parallel.
func TestTheParallelismKeyBeatsAConflictingGOFLAGS(t *testing.T) {
	dir := module(t, map[string]string{
		"f.go": passingSource,
		"f_test.go": "package fixture\n\nimport (\n\t\"flag\"\n\t\"testing\"\n)\n\n" +
			"func TestParallelFlag(t *testing.T) {\n\tif got := flag.Lookup(\"test.parallel\").Value.String(); got != \"2\" {\n\t\tt.Fatalf(\"test.parallel = %s, want 2\", got)\n\t}\n}\n",
	})
	t.Setenv("GOFLAGS", "-parallel=7")
	output, passed, err := runners.Test(ctx(), dir, runners.TestPlan{TestParallelism: 2})
	if err != nil || !passed {
		t.Errorf("the plan's -parallel must win over GOFLAGS: got %q, %v, %v", output, passed, err)
	}
	// And without the key, GOFLAGS is what applies, which proves the probe can tell them apart.
	if output, passed, err := runners.Test(ctx(), dir, runners.TestPlan{}); err == nil && passed {
		t.Errorf("the probe passed under GOFLAGS=-parallel=7 alone, so it proves nothing:\n%s", output)
	}
}
