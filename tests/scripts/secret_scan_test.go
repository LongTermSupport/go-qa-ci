package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

type secretRun struct {
	out  string
	log  string
	code int
}

// runSecretScan runs scripts/secret-scan.sh in repo. withStub puts the stub gitleaks first on PATH;
// without it PATH holds no gitleaks at all.
func runSecretScan(t *testing.T, repo string, withStub bool, stubExit string, args ...string) secretRun {
	t.Helper()
	script, err := filepath.Abs("../../scripts/secret-scan.sh")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	logDir := t.TempDir()
	logPath := filepath.Join(logDir, "log")
	writeFile(t, logPath, "")
	path := bin // an empty directory: no gitleaks anywhere on PATH
	if withStub {
		installStub(t, bin)
		path = bin + ":/usr/bin:/bin"
	}
	cmd := launchtest.Command(t, "bash", append([]string{script}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "PATH="+path, "STUB_LOG="+logPath, "STUB_EXIT="+stubExit)
	out, runErr := cmd.CombinedOutput()
	code := 0
	var exitErr *exec.ExitError
	if runErr != nil {
		if !errors.As(runErr, &exitErr) {
			t.Fatal(runErr)
		}
		code = exitErr.ExitCode()
	}
	root, err := os.OpenRoot(logDir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	logged, err := root.ReadFile("log")
	if err != nil {
		t.Fatal(err)
	}
	return secretRun{out: string(out), code: code, log: string(logged)}
}

func TestSecretScanRefusesWithoutGitleaks(t *testing.T) {
	f := newFixture(t)
	run := runSecretScan(t, f.repo, false, "0", "--tree")
	if run.code != 2 || !strings.Contains(run.out, "gitleaks is not installed") {
		t.Fatalf("code = %d, output:\n%s", run.code, run.out)
	}
}

func TestSecretScanRefusesSuppressionFiles(t *testing.T) {
	for _, name := range []string{".gitleaks.toml", ".gitleaksignore"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			writeFile(t, filepath.Join(f.repo, name), "x\n")
			run := runSecretScan(t, f.repo, true, "0", "--tree")
			if run.code != 2 || !strings.Contains(run.out, name+" is not allowed") {
				t.Fatalf("code = %d, output:\n%s", run.code, run.out)
			}
			if run.log != "" {
				t.Errorf("gitleaks must not run when a suppression file exists:\n%s", run.log)
			}
		})
	}
}

func TestSecretScanModesInvokeGitleaksWithoutSuppression(t *testing.T) {
	cases := map[string]struct {
		mode string
		want []string
	}{
		"history": {"--history", []string{"git ", "--log-opts=--all"}},
		"staged":  {"--staged", []string{"git ", "--pre-commit", "--staged"}},
		"tree":    {"--tree", []string{"dir "}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			run := runSecretScan(t, f.repo, true, "0", tc.mode)
			if run.code != 0 || !strings.Contains(run.out, "secret-scan: clean ("+tc.mode+")") {
				t.Fatalf("code = %d, output:\n%s", run.code, run.out)
			}
			for _, want := range append(tc.want, "--redact", "--ignore-gitleaks-allow", "--gitleaks-ignore-path") {
				if !strings.Contains(run.log, want) {
					t.Errorf("gitleaks arguments lack %q:\n%s", want, run.log)
				}
			}
		})
	}
}

func TestSecretScanPassesItsOwnPlaceholderConfigByAbsolutePath(t *testing.T) {
	own, err := filepath.Abs("../../placeholders/gitleaks.toml")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--history", "--staged", "--tree"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			// A consumer cannot shadow the config by putting one at the same relative path.
			if err := os.MkdirAll(filepath.Join(f.repo, "placeholders"), 0o750); err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(f.repo, "placeholders", "gitleaks.toml"), "[extend]\n")
			run := runSecretScan(t, f.repo, true, "0", mode)
			if run.code != 0 {
				t.Fatalf("code = %d, output:\n%s", run.code, run.out)
			}
			if !strings.Contains(run.log, "--config "+own) && !strings.Contains(run.log, "--config="+own) {
				t.Errorf("gitleaks was not given %s:\n%s", own, run.log)
			}
			if strings.Count(run.log, "--config") != 1 {
				t.Errorf("gitleaks must get exactly one --config:\n%s", run.log)
			}
		})
	}
}

func TestSecretScanFailsClosedWithoutItsPlaceholderConfig(t *testing.T) {
	scripts, err := filepath.Abs("../../scripts")
	if err != nil {
		t.Fatal(err)
	}
	scriptsRoot, err := os.OpenRoot(scripts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := scriptsRoot.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	body, err := scriptsRoot.ReadFile("secret-scan.sh")
	if err != nil {
		t.Fatal(err)
	}
	// A copy of the tree that holds the script and no placeholders directory.
	tree := t.TempDir()
	treeRoot, err := os.OpenRoot(tree)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := treeRoot.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if err := treeRoot.Mkdir("scripts", 0o750); err != nil {
		t.Fatal(err)
	}
	if err := treeRoot.WriteFile("scripts/secret-scan.sh", body, 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	bin := t.TempDir()
	installStub(t, bin)
	cmd := launchtest.Command(t, "bash", filepath.Join(tree, "scripts", "secret-scan.sh"), "--tree")
	cmd.Dir = f.repo
	cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin", "STUB_LOG="+filepath.Join(t.TempDir(), "log"), "STUB_EXIT=0")
	out, runErr := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(runErr, &exitErr) || exitErr.ExitCode() != 2 || !strings.Contains(string(out), "go-qa-ci is not whole") {
		t.Fatalf("want exit 2 naming the missing config, got %v:\n%s", runErr, out)
	}
}

func TestSecretScanDefaultModeIsHistory(t *testing.T) {
	f := newFixture(t)
	run := runSecretScan(t, f.repo, true, "0")
	if run.code != 0 || !strings.Contains(run.log, "--log-opts=--all") {
		t.Fatalf("code = %d, log:\n%s\noutput:\n%s", run.code, run.log, run.out)
	}
}

func TestSecretScanPropagatesFindingsAndNeverClaimsClean(t *testing.T) {
	f := newFixture(t)
	run := runSecretScan(t, f.repo, true, "1", "--tree")
	if run.code != 1 || strings.Contains(run.out, "clean") {
		t.Fatalf("code = %d, output:\n%s", run.code, run.out)
	}
}

func TestSecretScanRefusesUnknownMode(t *testing.T) {
	f := newFixture(t)
	run := runSecretScan(t, f.repo, true, "0", "--bogus")
	if run.code != 2 || run.log != "" {
		t.Fatalf("code = %d, log %q, output:\n%s", run.code, run.log, run.out)
	}
}

func TestSecretScanTreeDoesNotReadThroughSymlinkToOutsideFile(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(t.TempDir(), "outside.txt")
	writeFile(t, outside, "outside-only-content\n")
	if err := os.Symlink(outside, filepath.Join(f.repo, "link")); err != nil {
		t.Fatal(err)
	}
	git(t, f.repo, "add", "link")
	run := runSecretScan(t, f.repo, true, "0", "--tree")
	if run.code != 0 {
		t.Fatalf("code = %d, output:\n%s", run.code, run.out)
	}
	if strings.Contains(run.log, "outside-only-content") {
		t.Errorf("a file outside the repository was scanned:\n%s", run.log)
	}
	if !strings.Contains(run.log, "has "+plantedTerm) {
		t.Errorf("tracked content was not scanned:\n%s", run.log)
	}
}
