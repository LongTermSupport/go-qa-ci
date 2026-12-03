package cli_test

import (
	"path/filepath"
	"testing"
)

func TestRunShardUsageErrors(t *testing.T) {
	dir := gitModule(t)
	cases := map[string][]string{
		"shard without output":    {"run", "--shard", "1/2"},
		"output without shard":    {"run", "--coverage-out", "p"},
		"index past count":        {"run", "--shard", "3/2", "--coverage-out", "p"},
		"index zero":              {"run", "--shard", "0/2", "--coverage-out", "p"},
		"not a fraction":          {"run", "--shard", "two", "--coverage-out", "p"},
		"shard with changed":      {"run", "--shard", "1/2", "--coverage-out", "p", "--changed"},
		"shard with paths":        {"run", "--shard", "1/2", "--coverage-out", "p", "-p", "leaf"},
		"merge with shard":        {"run", "-t", "test", "--shard", "1/2", "--coverage-out", "p", "--merge-coverage", "p"},
		"merge with changed":      {"run", "--merge-coverage", "p", "--changed"},
		"merge with paths":        {"run", "--merge-coverage", "p", "-p", "leaf"},
		"plus sign index":         {"run", "-t", "test", "--shard", "+1/2", "--coverage-out", "p"},
		"shard without test":      {"run", "-t", "coverage", "--shard", "1/2", "--coverage-out", "p"},
		"merge without coverage":  {"run", "-t", "test", "--merge-coverage", "p"},
		"shard count not numeric": {"run", "--shard", "1/x", "--coverage-out", "p"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			code, _, errOut := runWith(&recorder{}, append([]string{"--root", dir}, args...)...)
			if code != 2 || errOut == "" {
				t.Fatalf("exit %d, stderr %q", code, errOut)
			}
		})
	}
}

func TestRunHandsTheShardToTheExecutor(t *testing.T) {
	t.Setenv("CI", "")
	out := t.TempDir()
	rec := &recorder{}
	code, _, errOut := runWith(rec, "--root", gitModule(t), "run", "-t", "test", "--shard", "2/4", "--coverage-out", out)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if rec.ctx.Shard.Index != 2 || rec.ctx.Shard.Count != 4 || !rec.ctx.Shard.Sharded() || rec.ctx.CoverageOut != out {
		t.Errorf("context %+v", rec.ctx)
	}
}

func TestRunHandsTheMergeDirectoryToTheExecutorAsAnAbsolutePath(t *testing.T) {
	t.Setenv("CI", "")
	rec := &recorder{}
	code, _, errOut := runWith(rec, "--root", gitModule(t), "run", "-t", "coverage", "--merge-coverage", "profiles")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !filepath.IsAbs(rec.ctx.MergeCoverage) || rec.ctx.Shard.Sharded() {
		t.Errorf("context %+v", rec.ctx)
	}
}
