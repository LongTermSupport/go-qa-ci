package runners_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

func TestShardOfDealsEveryPackageToExactlyOneShard(t *testing.T) {
	packages := []string{"a", "b", "c", "d", "e"}
	var all []string
	for index := 1; index <= 3; index++ {
		all = append(all, runners.ShardOf(packages, index, 3)...)
	}
	if len(all) != len(packages) {
		t.Fatalf("the shards hold %v, want each of %v once", all, packages)
	}
	if got := runners.ShardOf(packages, 2, 3); !reflect.DeepEqual(got, []string{"b", "e"}) {
		t.Errorf("shard 2 of 3 is %v", got)
	}
	if got := runners.ShardOf([]string{"a"}, 2, 3); len(got) != 0 {
		t.Errorf("a shard past the packages holds %v", got)
	}
}

func TestProfileFileNamesTheModuleAndTheShard(t *testing.T) {
	if got := runners.ProfileFile("", 2, 4); got != "_root.2of4.cover" {
		t.Errorf("got %q", got)
	}
	if got := runners.ProfileFile("tools/x", 1, 2); got != "tools_sx.1of2.cover" {
		t.Errorf("got %q", got)
	}
}

func shardModule(t *testing.T) string {
	t.Helper()
	return module(t, map[string]string{
		"a/a.go":      "package a\n\nfunc Used() int { return 1 }\n",
		"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tif Used() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
		"b/b.go":      "package b\n\nfunc Used() int { return 1 }\n\nfunc Never() int { return 2 }\n",
		"b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc TestUsed(t *testing.T) {\n\tif Used() != 1 {\n\t\tt.Fatal(\"bad\")\n\t}\n}\n",
	})
}

// The merge of the shards' profiles is the coverage of the unsharded run.
func TestMergedCoverageOfTheShardsIsTheCoverageOfTheWholeRun(t *testing.T) {
	dir := shardModule(t)
	profiles := t.TempDir()
	packages, err := runners.ListPackages(ctx(), dir)
	if err != nil || !reflect.DeepEqual(packages, []string{"example.com/fixture/a", "example.com/fixture/b"}) {
		t.Fatalf("packages %v, %v", packages, err)
	}
	for index := 1; index <= 2; index++ {
		plan := runners.TestPlan{
			Batches:    []runners.Batch{{Packages: runners.ShardOf(packages, index, 2)}},
			ProfileOut: filepath.Join(profiles, runners.ProfileFile("", index, 2)),
		}
		if _, passed, _, err := runners.TestAndMeasure(ctx(), dir, nil, plan); err != nil || !passed {
			t.Fatalf("shard %d: passed %v, %v", index, passed, err)
		}
	}
	whole, err := runners.MeasureCoverage(ctx(), dir, nil, runners.TestPlan{Batches: []runners.Batch{{}}})
	if err != nil {
		t.Fatal(err)
	}
	merged, found, err := runners.MergedCoverage(ctx(), dir, profiles, "")
	if err != nil || !found {
		t.Fatalf("found %v, %v", found, err)
	}
	if merged.Total != whole.Total || merged.Statements != whole.Statements || len(merged.Uncovered) != 1 {
		t.Errorf("merged %+v, whole %+v", merged, whole)
	}
}

func TestMergedCoverageNeedsEveryShard(t *testing.T) {
	dir := shardModule(t)
	profiles := t.TempDir()
	if err := runners.WriteEmptyProfile(filepath.Join(profiles, runners.ProfileFile("", 1, 2))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runners.MergedCoverage(ctx(), dir, profiles, ""); err == nil || !strings.Contains(err.Error(), "shard 2 of 2") {
		t.Errorf("a missing shard: %v", err)
	}
	if err := runners.WriteEmptyProfile(filepath.Join(profiles, runners.ProfileFile("", 2, 3))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runners.MergedCoverage(ctx(), dir, profiles, ""); err == nil || !strings.Contains(err.Error(), "disagree") {
		t.Errorf("two shard counts: %v", err)
	}
}

func TestMergedCoverageReportsAModuleWithNoProfile(t *testing.T) {
	_, found, err := runners.MergedCoverage(ctx(), shardModule(t), t.TempDir(), "other")
	if err != nil || found {
		t.Errorf("found %v, %v", found, err)
	}
	if _, _, err = runners.MergedCoverage(ctx(), shardModule(t), filepath.Join(t.TempDir(), "absent"), ""); err == nil {
		t.Error("a missing directory was read")
	}
}

func TestWriteEmptyProfileMakesTheDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "deep", "p.cover")
	if err := runners.WriteEmptyProfile(path); err != nil {
		t.Fatal(err)
	}
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if data, err := dir.ReadFile("p.cover"); err != nil || !strings.HasPrefix(string(data), "mode:") {
		t.Errorf("%q, %v", data, err)
	}
}

func TestProfileFileNeverSharesANameBetweenModules(t *testing.T) {
	if runners.ProfileFile("a/b", 1, 2) == runners.ProfileFile("a_b", 1, 2) || runners.ProfileFile("", 1, 2) == runners.ProfileFile("_root", 1, 2) {
		t.Error("two modules share a profile name")
	}
}

func TestRemoveProfileForgivesAnAbsentFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.cover")
	if err := runners.RemoveProfile(path); err != nil {
		t.Fatal(err)
	}
	if err := runners.WriteEmptyProfile(path); err != nil {
		t.Fatal(err)
	}
	if err := runners.RemoveProfile(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("the profile survived")
	}
}
