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
	emptyBashAllowlist = "# measurer: 2\n"
	tinyScript         = "#!/usr/bin/env bash\nset -euo pipefail\necho hi\n"
)

func bigScript(lines int) string {
	return "#!/usr/bin/env bash\nset -euo pipefail\n" + strings.Repeat("echo x\n", lines)
}

// bashRepo commits the files into a fresh repository and returns its root and a configuration
// that compares the allowlist with HEAD, as a test repository has no origin.
func bashRepo(t *testing.T, files map[string]string) (string, config.Config) {
	t.Helper()
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	put(t, root, files)
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "seed")
	cfg := config.Default()
	cfg.BashLimits.Base = "HEAD"
	return root, cfg
}

func runBashLimits(t *testing.T, root string, cfg config.Config) (pipeline.Outcome, string) {
	t.Helper()
	var stderr bytes.Buffer
	outcome := tools.Executor{Ctx: tools.Context{Root: root, Config: cfg}, Stderr: &stderr}.Run(pipeline.Step{Name: "bash-limits"})
	return outcome, stderr.String()
}

func TestBashLimitsIsADetectorAndOffByDefault(t *testing.T) {
	t.Parallel()
	tool, found := tools.FromName("bash-limits")
	if !found || tool.Phase != pipeline.PhaseDetectors {
		t.Fatalf("bash-limits: found=%v phase=%v", found, tool.Phase)
	}
	if tool.Enabled(config.Default().Tools) {
		t.Fatal("bash-limits must be opt-in: a repository with bash over the limits fails it until it is seeded")
	}
}

func TestBashLimitsPassesACleanTreeWithAnEmptyAllowlist(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "scripts/small.bash": tinyScript})
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindPassed || stderr != "" {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsFailsABreachNamingTheRuleAndTheFile(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "scripts/big.bash": bigScript(61)})
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.BashLimitsBreach+"]") || !strings.Contains(stderr, "--> scripts/big.bash") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsHonoursTheConfiguredExemptions(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "tests/big.bash": bigScript(70)})
	if outcome, stderr := runBashLimits(t, root, cfg); outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "tests/big.bash") {
		t.Fatalf("without an exemption: outcome %+v, stderr %q", outcome, stderr)
	}
	cfg.BashLimits.Exempt = []config.BashExemption{{Pattern: "tests/", Reason: "test suites", Tests: true}}
	if outcome, stderr := runBashLimits(t, root, cfg); outcome.Kind != pipeline.KindPassed {
		t.Fatalf("with the exemption: outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsFailsAMissingAllowlistAsInvalid(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"scripts/small.bash": tinyScript})
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.BashLimitsInvalid+"]") || !strings.Contains(stderr, "--> qa/bash-limits.allowlist") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsFailsAnEntryAddedAgainstTheBaseAsRatchet(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "scripts/small.bash": tinyScript})
	put(t, root, map[string]string{
		"scripts/big.bash":         bigScript(70),
		"qa/bash-limits.allowlist": "# measurer: 2\nscripts/big.bash\t99\t0\t99\t-\n",
	})
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.BashLimitsRatchet+"]") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsFailsADaemonOwnedFileNoUpgradeShippedAsUnshipped(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "tools/mk.bash": bigScript(70)})
	cfg.BashLimits.DaemonOwned = []config.BashDaemonOwned{{Path: "tools/mk.bash", Reason: "deployed by the daemon"}}
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.BashLimitsUnshipped+"]") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsAcceptsADaemonOwnedFileAnUpgradeCommitNames(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{"qa/bash-limits.allowlist": emptyBashAllowlist, "tools/mk.bash": bigScript(70)})
	put(t, root, map[string]string{"stamp": "x\n"})
	runGit(t, root, "add", "-A")
	runGit(t, root, "commit", "-q", "-m", "hooks daemon upgrade\n\n<<<UPGRADE_METADATA\nmodified_files=tools/mk.bash\nUPGRADE_METADATA>>>\n")
	cfg.BashLimits.DaemonOwned = []config.BashDaemonOwned{{Path: "tools/mk.bash", Reason: "deployed by the daemon"}}
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindPassed {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestBashLimitsFailsAMaskedSubstitution(t *testing.T) {
	t.Parallel()
	root, cfg := bashRepo(t, map[string]string{
		"qa/bash-limits.allowlist": emptyBashAllowlist,
		"scripts/mask.bash":        "#!/usr/bin/env bash\nset -euo pipefail\nf() {\n\tlocal x=$(false)\n\techo \"$x\"\n}\nf\n",
	})
	outcome, stderr := runBashLimits(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.BashLimitsMasked+"]") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}
