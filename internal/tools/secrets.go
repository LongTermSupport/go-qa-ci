package tools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// gitleaksBinary is the scanner's program name.
const gitleaksBinary = "gitleaks"

// secretsOutputCap is how many lines of gitleaks' own report a finding carries.
const secretsOutputCap = 40

// suppressionFiles are the files that would let a project hide a finding from gitleaks; the
// step refuses to run while a project tracks one, so no allowlist can make the scan pass.
var suppressionFiles = []string{".gitleaks.toml", ".gitleaksignore"}

// runSecrets scans the commits the change adds for credentials, keys and tokens with gitleaks.
// The commits are those after the merge base of HEAD with the configured base ref, so a change is
// judged by what it adds and old history never blocks it. The scan runs with the tool's own
// rules only: a tracked suppression file, or a gitleaks setting in the environment, is never
// read, and a tracked suppression file is itself a finding. A scan that cannot be run (no
// gitleaks, no base, a suppression file) fails; it is never a pass.
func (e Executor) runSecrets() pipeline.Outcome {
	ctx := context.Background()
	if tracked, err := e.trackedSuppressionFiles(ctx); err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(err.Error())})
	} else if len(tracked) > 0 {
		return e.reportAll([]finding.Finding{{
			Rule: builtin.SecretsInvalid, Path: tracked[0],
			Message: "this file is a suppression file of the secret scan, and the scan runs without one: remove it, or set tools.secrets = false for the project",
		}})
	}
	if err := runners.Locate(gitleaksBinary); err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(err.Error())})
	}
	base := e.Ctx.Config.Secrets.Base
	mergeBase, err := e.gitLine(ctx, "merge-base", "--end-of-options", base, "HEAD")
	if err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(fmt.Sprintf("the base ref %q has no merge base with HEAD: %v", base, err))})
	}
	head, err := e.gitLine(ctx, "rev-parse", "HEAD")
	if err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(err.Error())})
	}
	if mergeBase == head {
		return e.passNote("no commit past %s: the change adds nothing to scan", base)
	}
	return e.scanSecrets(ctx, mergeBase+".."+head)
}

// scanSecrets runs gitleaks over the commit range and turns its exit status into the outcome:
// 0 clean, 1 found (reported redacted), anything else a scan that did not run.
func (e Executor) scanSecrets(ctx context.Context, commits string) pipeline.Outcome {
	empty, err := os.MkdirTemp("", "go-qa-gitleaks-")
	if err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(err.Error())})
	}
	outcome := e.gitleaksOutcome(ctx, commits, empty)
	if rmErr := os.RemoveAll(empty); rmErr != nil {
		return e.fail("removing %s: %v", empty, rmErr)
	}
	return outcome
}

// gitleaksOutcome runs gitleaks with ignorePath, an empty directory, as its ignore path.
func (e Executor) gitleaksOutcome(ctx context.Context, commits, ignorePath string) pipeline.Outcome {
	out, err := runners.CaptureEnv(ctx, e.Ctx.Root, gitleaksEnvCleared(os.Environ()), gitleaksBinary,
		"git", "--no-banner", "--redact", "--ignore-gitleaks-allow",
		"--gitleaks-ignore-path", ignorePath, "--log-opts="+commits, ".")
	if err != nil {
		return e.reportAll([]finding.Finding{secretsInvalid(err.Error())})
	}
	switch out.Code {
	case 0:
		return pipeline.Passed()
	case 1:
		return e.reportAll([]finding.Finding{{
			Rule:    builtin.SecretsFound,
			Message: "gitleaks found a credential, key or token in a commit this change adds (values redacted):\n" + cappedLines(out.Combined(), secretsOutputCap),
		}})
	default:
		return e.reportAll([]finding.Finding{secretsInvalid(fmt.Sprintf("gitleaks exited with status %d: %s", out.Code, cappedLines(out.Combined(), secretsOutputCap)))})
	}
}

// trackedSuppressionFiles are the suppression files the repository tracks, at its root.
func (e Executor) trackedSuppressionFiles(ctx context.Context) ([]string, error) {
	out, err := runners.Capture(ctx, e.Ctx.Root, "git", append([]string{"ls-files", "--"}, suppressionFiles...)...)
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("git ls-files exited with status %d: %s", out.Code, strings.TrimSpace(out.Stderr))
	}
	return strings.Fields(out.Stdout), nil
}

// gitLine is the one line a git command prints; a failing command is an error.
func (e Executor) gitLine(ctx context.Context, args ...string) (string, error) {
	out, err := runners.Capture(ctx, e.Ctx.Root, "git", args...)
	if err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("git %s exited with status %d: %s", args[0], out.Code, strings.TrimSpace(out.Stderr))
	}
	return strings.TrimSpace(out.Stdout), nil
}

// passNote writes a diagnostic line and passes the step.
func (e Executor) passNote(format string, args ...any) pipeline.Outcome {
	if outcome, failed := e.report(format, args...); failed {
		return outcome
	}
	return pipeline.Passed()
}

// gitleaksEnvCleared is the KEY= entries that empty each GITLEAKS_* setting of env, so the scan
// reads no configuration, ignore path or report option from the environment.
func gitleaksEnvCleared(env []string) []string {
	var cleared []string
	for _, kv := range env {
		if name, _, found := strings.Cut(kv, "="); found && strings.HasPrefix(name, "GITLEAKS_") {
			cleared = append(cleared, name+"=")
		}
	}
	return cleared
}

// cappedLines is s trimmed, cut to the first n lines with a count of the rest.
func cappedLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:n], "\n") + fmt.Sprintf("\n... and %d more lines", len(lines)-n)
}

// secretsInvalid is a finding that the secret scan could not be run.
func secretsInvalid(message string) finding.Finding {
	return finding.Finding{Rule: builtin.SecretsInvalid, Message: message}
}
