package tools_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// gitIn runs git in dir with a fixed identity and no signing, failing the test on an error.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{
		"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main",
	}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// secretsRepo is a repository with a base commit on main and, when change is not empty, one more
// commit adding that file on a branch; it returns the root.
func secretsRepo(t *testing.T, change map[string]string) string {
	t.Helper()
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	if err := os.WriteFile(filepath.Join(root, "base.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "base")
	gitIn(t, root, "switch", "-q", "-c", "change")
	if len(change) == 0 {
		return root
	}
	for name, text := range change {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "change")
	return root
}

func secretsConfig() config.Config {
	cfg := config.Default()
	cfg.Secrets.Base = "main"
	return cfg
}

func runSecretsStep(t *testing.T, root string) (pipeline.Outcome, string) {
	t.Helper()
	return runStep(t, tools.Context{Root: root, Config: secretsConfig()}, "secrets")
}

func TestSecretsPassesACleanChangeAndScansOnlyTheCommitsItAdds(t *testing.T) {
	log := faketool.Install(t, "gitleaks", faketool.Spec{})
	root := secretsRepo(t, map[string]string{"a.txt": "a\n"})
	outcome, stderr := runSecretsStep(t, root)
	if outcome.Kind != pipeline.KindPassed || stderr != "" {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	calls := faketool.Calls(t, log)
	if len(calls) != 1 {
		t.Fatalf("calls = %q", calls)
	}
	mergeBase, head := gitIn(t, root, "rev-parse", "main"), gitIn(t, root, "rev-parse", "HEAD")
	args := strings.Split(calls[0], "\t")[1]
	for _, want := range []string{"git", "--no-banner", "--redact", "--ignore-gitleaks-allow", "--gitleaks-ignore-path", "--log-opts=" + mergeBase + ".." + head} {
		if !slices.Contains(strings.Fields(args), want) {
			t.Errorf("no %q in the gitleaks arguments: %s", want, args)
		}
	}
}

func TestSecretsPassesAChangeWithNoCommitPastTheBase(t *testing.T) {
	log := faketool.Install(t, "gitleaks", faketool.Spec{})
	outcome, stderr := runSecretsStep(t, secretsRepo(t, nil))
	if outcome.Kind != pipeline.KindPassed || !strings.Contains(stderr, "no commit past main") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
	if calls := faketool.Calls(t, log); len(calls) != 0 {
		t.Errorf("nothing was added, yet gitleaks ran: %q", calls)
	}
}

func TestSecretsFailsAFindingAndKeepsGitleaksOwnRedactedReport(t *testing.T) {
	faketool.Install(t, "gitleaks", faketool.Spec{Code: 1, Stderr: "Finding: key = REDACTED\nFile: a.txt\n"})
	outcome, stderr := runSecretsStep(t, secretsRepo(t, map[string]string{"a.txt": "a\n"}))
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, builtin.SecretsFound) || !strings.Contains(stderr, "key = REDACTED") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

func TestSecretsFailsAScanThatDidNotRunNeverPassesIt(t *testing.T) {
	faketool.Install(t, "gitleaks", faketool.Spec{Code: 2, Stderr: "boom\n"})
	outcome, stderr := runSecretsStep(t, secretsRepo(t, map[string]string{"a.txt": "a\n"}))
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, builtin.SecretsInvalid) || !strings.Contains(stderr, "status 2") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

func TestSecretsFailsWhenTheBaseRefHasNoMergeBase(t *testing.T) {
	log := faketool.Install(t, "gitleaks", faketool.Spec{})
	root := secretsRepo(t, map[string]string{"a.txt": "a\n"})
	cfg := secretsConfig()
	cfg.Secrets.Base = "no-such-ref"
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "secrets")
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, builtin.SecretsInvalid) || !strings.Contains(stderr, "no-such-ref") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
	if calls := faketool.Calls(t, log); len(calls) != 0 {
		t.Errorf("gitleaks ran with no base: %q", calls)
	}
}

func TestSecretsFailsWhenGitleaksIsNotInstalled(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	root := secretsRepo(t, map[string]string{"a.txt": "a\n"})
	t.Setenv("PATH", bin)
	outcome, stderr := runSecretsStep(t, root)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, builtin.SecretsInvalid) || !strings.Contains(stderr, "gitleaks") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

// A tracked suppression file would let a project hide a finding, so the step fails on it and never
// runs the scan.
func TestSecretsFailsATrackedSuppressionFileAndDoesNotScan(t *testing.T) {
	for _, name := range []string{".gitleaks.toml", ".gitleaksignore"} {
		log := faketool.Install(t, "gitleaks", faketool.Spec{})
		root := secretsRepo(t, map[string]string{name: "x\n"})
		outcome, stderr := runSecretsStep(t, root)
		if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, builtin.SecretsInvalid) || !strings.Contains(stderr, name) {
			t.Errorf("%s: got %+v\n%s", name, outcome, stderr)
		}
		if calls := faketool.Calls(t, log); len(calls) != 0 {
			t.Errorf("%s: gitleaks ran beside a suppression file: %q", name, calls)
		}
	}
}

// The scan reads no gitleaks setting from the environment: each GITLEAKS_ entry is emptied.
func TestGitleaksEnvIsClearedEntryByEntry(t *testing.T) {
	got := tools.GitleaksEnvCleared([]string{"PATH=/bin", "GITLEAKS_CONFIG=/x/.gitleaks.toml", "GITLEAKS_BASELINE_PATH=/y", "HOME=/h", "GITLEAKS_NOBANNER"})
	want := []string{"GITLEAKS_CONFIG=", "GITLEAKS_BASELINE_PATH="}
	if !slices.Equal(got, want) {
		t.Errorf("cleared = %q, want %q", got, want)
	}
}
