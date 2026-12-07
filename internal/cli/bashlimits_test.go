package cli_test

import (
	"strings"
	"testing"
)

const bashHeader = "#!/usr/bin/env bash\nset -euo pipefail\n"

func bashFile(lines int) string { return bashHeader + strings.Repeat("echo x\n", lines) }

// bashModule is a committed module with one small and one over-limit bash file.
func bashModule(t *testing.T) string {
	t.Helper()
	dir := module(t, "[bash_limits]\nbase = \"HEAD\"\n")
	writeIn(t, dir, "scripts/small.bash", bashFile(3))
	writeIn(t, dir, "scripts/big.bash", bashFile(80))
	gitIn(t, dir, "init")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "initial")
	return dir
}

func seedAndCommit(t *testing.T, dir string) {
	t.Helper()
	code, out, errOut := run("--root", dir, "bash-limits", "--seed")
	if code != 0 {
		t.Fatalf("seed: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "seed the allowlist")
}

func TestBashLimitsSeedWritesTheAllowlistOfTheFilesOverTheLimits(t *testing.T) {
	dir := bashModule(t)
	code, out, errOut := run("--root", dir, "bash-limits", "--seed")
	if code != 0 || !strings.Contains(out, "seeded") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "seed the allowlist")
	code, out, errOut = run("--root", dir, "run", "-t", "bash-limits")
	if code != 0 {
		t.Fatalf("a seeded tree must pass: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBashLimitsSeedRefusesToReseed(t *testing.T) {
	dir := bashModule(t)
	seedAndCommit(t, dir)
	code, out, errOut := run("--root", dir, "bash-limits", "--seed")
	if code == 0 || !strings.Contains(errOut, "refusing") {
		t.Fatalf("second seed: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBashLimitsUpdateLowersARecordAndNeverRaisesOne(t *testing.T) {
	dir := bashModule(t)
	seedAndCommit(t, dir)
	writeIn(t, dir, "scripts/big.bash", bashFile(70))
	code, out, errOut := run("--root", dir, "bash-limits", "--update")
	if code != 0 {
		t.Fatalf("update: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
	writeIn(t, dir, "scripts/big.bash", bashFile(90))
	code, out, errOut = run("--root", dir, "bash-limits", "--update")
	if code == 0 || !strings.Contains(errOut, "gqaci.bashlimits.ratchet") {
		t.Fatalf("a grown file must be refused under the ratchet rule: exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestBashLimitsRejectsTwoModesAndStrayArguments(t *testing.T) {
	dir := bashModule(t)
	for _, args := range [][]string{{"--seed", "--update"}, {"--nope"}, {"stray"}} {
		code, out, errOut := run(append([]string{"--root", dir, "bash-limits"}, args...)...)
		if code != 2 {
			t.Errorf("%v: exit %d, want 2 (stdout %q, stderr %q)", args, code, out, errOut)
		}
	}
}
