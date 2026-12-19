package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/bashlimits/cli"
	"github.com/LongTermSupport/go-qa-ci/internal/bashlimitscore"
)

const smallScript = "#!/usr/bin/env bash\nset -euo pipefail\necho hi\n"

// bigScript is over the code-line limit (60), so a repository holding it needs an allowlist row.
func bigScript() string {
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\nset -euo pipefail\n")
	for i := range 70 {
		fmt.Fprintf(&b, "echo %d\n", i)
	}
	return b.String()
}

// repo makes a git repository with one commit holding files and returns its root.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	for name, text := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-q", "-m", "init")
	return dir
}

type run struct {
	code     int
	out, err string
}

func app(t *testing.T, dir string, args ...string) run {
	t.Helper()
	var out, errOut bytes.Buffer
	a := &cli.App{Git: bashlimitscore.OSGit{}, Out: &out, Err: &errOut}
	code := a.Run(context.Background(), dir, append([]string{"--base", "HEAD"}, args...))
	return run{code, out.String(), errOut.String()}
}

func TestHelpPrintsTheUsageAndExitsOK(t *testing.T) {
	var out, errOut bytes.Buffer
	a := &cli.App{Git: bashlimitscore.OSGit{}, Out: &out, Err: &errOut}
	if code := a.Run(context.Background(), t.TempDir(), []string{"-h"}); code != cli.ExitOK {
		t.Errorf("exit %d", code)
	}
	for _, want := range []string{"usage:", "--base", "--update", "--remeasure", "--seed", "--root", "--allowlist", cli.DefaultAllowlist} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("the usage lacks %q:\n%s", want, errOut.String())
		}
	}
}

func TestBadCommandLinesAreUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown flag":        {"--bogus"},
		"two modes":           {"--update", "--seed"},
		"extra argument":      {"extra"},
		"allowlist escapes":   {"--allowlist", "../x"},
		"absolute allowlist":  {"--allowlist", "/etc/x"},
		"remeasure with seed": {"--remeasure", "--seed"},
	} {
		var out, errOut bytes.Buffer
		a := &cli.App{Git: bashlimitscore.OSGit{}, Out: &out, Err: &errOut}
		code := a.Run(context.Background(), t.TempDir(), args)
		if code != cli.ExitUsage || !strings.Contains(errOut.String(), "✗ bash-limits:") || !strings.Contains(errOut.String(), "usage:") {
			t.Errorf("%s: exit %d, stderr %q", name, code, errOut.String())
		}
		if out.Len() != 0 {
			t.Errorf("%s: wrote to stdout: %q", name, out.String())
		}
	}
}

// commitAll commits whatever is in dir, so a later --base HEAD sees it as the committed state.
func commitAll(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "more"}} {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestSeedThenCheckPassesAndSeedAgainIsRefused(t *testing.T) {
	dir := repo(t, map[string]string{"big.bash": bigScript(), "small.bash": smallScript})
	seeded := app(t, dir, "--seed")
	if seeded.code != cli.ExitOK || !strings.HasPrefix(seeded.out, "BASH-LIMITS-SEEDED ") {
		t.Fatalf("seed: %+v", seeded)
	}
	commitAll(t, dir)
	again := app(t, dir, "--seed")
	if again.code != cli.ExitFailure || !strings.Contains(again.err, "refusing to --seed") {
		t.Errorf("a second seed: %+v", again)
	}
	checked := app(t, dir)
	if checked.code != cli.ExitOK || !strings.HasPrefix(checked.out, "BASH-LIMITS-OK 2 bash files") || checked.err != "" {
		t.Errorf("check after seed: %+v", checked)
	}
}

func TestAnOverLimitFileWithoutARecordIsFindingsAndExitFailure(t *testing.T) {
	dir := repo(t, map[string]string{"big.bash": bigScript(), cli.DefaultAllowlist: bashlimitscore.Allowlist{}.Format()})
	got := app(t, dir)
	if got.code != cli.ExitFailure || !strings.Contains(got.err, "✗ bash-limits: big.bash") || !strings.Contains(got.err, "finding(s)") || got.out != "" {
		t.Errorf("got %+v", got)
	}
}

func TestAMissingAllowlistCannotRun(t *testing.T) {
	got := app(t, repo(t, map[string]string{"x.bash": smallScript}))
	if got.code != cli.ExitCannotRun || !strings.Contains(got.err, "✗ bash-limits:") || !strings.Contains(got.err, cli.DefaultAllowlist) {
		t.Errorf("got %+v", got)
	}
}

type brokenGit struct{}

func (brokenGit) Run(context.Context, string, ...string) (string, error) {
	return "", errors.New("git is broken")
}

func TestAGitFailureCannotRun(t *testing.T) {
	var out, errOut bytes.Buffer
	a := &cli.App{Git: brokenGit{}, Out: &out, Err: &errOut}
	code := a.Run(context.Background(), t.TempDir(), nil)
	if code != cli.ExitCannotRun || !strings.Contains(errOut.String(), "git is broken") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

// A verdict nobody could read is not a pass.
func TestAnUnwritableVerdictCannotRun(t *testing.T) {
	dir := repo(t, map[string]string{"x.bash": smallScript})
	if seeded := app(t, dir, "--seed"); seeded.code != cli.ExitOK {
		t.Fatalf("seed: %+v", seeded)
	}
	a := &cli.App{Git: bashlimitscore.OSGit{}, Out: failingWriter{}, Err: &bytes.Buffer{}}
	if code := a.Run(context.Background(), dir, []string{"--base", "HEAD"}); code != cli.ExitCannotRun {
		t.Errorf("exit %d, want %d", code, cli.ExitCannotRun)
	}
}

// A repository whose allowlist lives elsewhere sets App.DefaultAllowlist: a stage that passes no
// --allowlist must find it, and the usage must name it.
func TestTheDefaultAllowlistIsTheAppsOwn(t *testing.T) {
	const where = "qa/bash-limits.allowlist"
	dir := repo(t, map[string]string{"small.bash": smallScript, where: bashlimitscore.Allowlist{}.Format()})
	var out, errOut bytes.Buffer
	a := &cli.App{Git: bashlimitscore.OSGit{}, Out: &out, Err: &errOut, DefaultAllowlist: where}
	if code := a.Run(context.Background(), dir, []string{"--base", "HEAD"}); code != cli.ExitOK || !strings.HasPrefix(out.String(), "BASH-LIMITS-OK ") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, out.String(), errOut.String())
	}
	errOut.Reset()
	if code := a.Run(context.Background(), dir, []string{"-h"}); code != cli.ExitOK || !strings.Contains(errOut.String(), where) || strings.Contains(errOut.String(), cli.DefaultAllowlist) {
		t.Errorf("the usage must name %s only:\n%s", where, errOut.String())
	}
}

// The texts that tell the reader what to run name the app's own command, never go-qa's.
func TestMessagesNameTheAppsCommand(t *testing.T) {
	for _, program := range []string{"", "mytool"} {
		name := program
		if name == "" {
			name = "qa-bash-limits"
		}
		var out, errOut bytes.Buffer
		a := &cli.App{Git: bashlimitscore.OSGit{}, Out: &out, Err: &errOut, Program: program}
		code := a.Run(context.Background(), repo(t, map[string]string{"x.bash": smallScript}), []string{"--base", "HEAD"})
		if code != cli.ExitCannotRun || !strings.Contains(errOut.String(), name+" --seed") || strings.Contains(errOut.String(), "go-qa") {
			t.Errorf("program %q: exit %d, stderr %q", program, code, errOut.String())
		}
		dir := repo(t, map[string]string{"x.bash": smallScript})
		errOut.Reset()
		if code := a.Run(context.Background(), dir, []string{"--seed"}); code != cli.ExitOK {
			t.Fatalf("seed: %d %q", code, errOut.String())
		}
		header, err := readAllowlist(dir)
		if err != nil || !strings.Contains(string(header), "("+name+").") || strings.Contains(string(header), "go-qa") {
			t.Errorf("program %q: header %q, %v", program, header, err)
		}
	}
}

func TestUpdateLowersARecordAndSaysSoOnStderr(t *testing.T) {
	dir := repo(t, map[string]string{"big.bash": bigScript(), cli.DefaultAllowlist: bashlimitscore.Allowlist{"big.bash": {Code: 500, Stmts: 500}}.Format()})
	got := app(t, dir, "--update")
	if got.code != cli.ExitOK || !strings.Contains(got.err, "bash-limits: update rewrote the allowlist: 1 -> 1 entries") || !strings.HasPrefix(got.out, "BASH-LIMITS-OK ") {
		t.Errorf("got %+v", got)
	}
	text, err := readAllowlist(dir)
	if err != nil || strings.Contains(string(text), "\t500\t") {
		t.Errorf("the record was not lowered: %q, %v", text, err)
	}
}

// A refused rewrite says which file stopped it.
func TestARefusedUpdateNamesTheFile(t *testing.T) {
	dir := repo(t, map[string]string{"big.bash": bigScript(), cli.DefaultAllowlist: bashlimitscore.Allowlist{"big.bash": {Code: 10, Stmts: 10}}.Format()})
	got := app(t, dir, "--update")
	if got.code != cli.ExitFailure || !strings.Contains(got.err, "big.bash") || got.out != "" {
		t.Errorf("got %+v", got)
	}
}

func TestRemeasureAtTheCurrentMeasurerCannotRun(t *testing.T) {
	dir := repo(t, map[string]string{"small.bash": smallScript, cli.DefaultAllowlist: bashlimitscore.Allowlist{}.Format()})
	got := app(t, dir, "--remeasure")
	if got.code != cli.ExitCannotRun || !strings.Contains(got.err, "already at measurer") {
		t.Errorf("got %+v", got)
	}
}

// The root must be the git top level; a subdirectory is refused loudly, never judged by half.
func TestARootBelowTheGitTopLevelCannotRun(t *testing.T) {
	dir := repo(t, map[string]string{"sub/small.bash": smallScript, cli.DefaultAllowlist: bashlimitscore.Allowlist{}.Format()})
	got := app(t, dir, "--root", filepath.Join(dir, "sub"))
	if got.code != cli.ExitCannotRun || !strings.Contains(got.err, "top level") {
		t.Errorf("got %+v", got)
	}
}

// The consumers' rule, kept: a base with no allowlist cannot judge a list that has an entry, so
// the run cannot run (exit 2) even for the list --seed wrote; an empty list passes. It fails closed.
func TestABaseWithoutAnAllowlistCannotJudgeANonEmptyList(t *testing.T) {
	dir := repo(t, map[string]string{"big.bash": bigScript()})
	if seeded := app(t, dir, "--seed"); seeded.code != cli.ExitOK {
		t.Fatalf("seed: %+v", seeded)
	}
	if got := app(t, dir); got.code != cli.ExitCannotRun || !strings.Contains(got.err, "has no allowlist") {
		t.Errorf("a non-empty list against a base that has none must exit 2: %+v", got)
	}
	empty := repo(t, map[string]string{"small.bash": smallScript})
	if seeded := app(t, empty, "--seed"); seeded.code != cli.ExitOK {
		t.Fatalf("seed: %+v", seeded)
	}
	if got := app(t, empty); got.code != cli.ExitOK {
		t.Errorf("an empty list passes against a base that has none: %+v", got)
	}
}

// Writing the allowlist creates its directory (mode 0750); the consumers' copies failed there.
func TestSeedCreatesAMissingAllowlistDirectory(t *testing.T) {
	dir := repo(t, map[string]string{"small.bash": smallScript})
	got := app(t, dir, "--seed", "--allowlist", "new/dir/list")
	if got.code != cli.ExitOK {
		t.Fatalf("got %+v", got)
	}
	info, err := os.Stat(filepath.Join(dir, "new", "dir"))
	if err != nil || !info.IsDir() || info.Mode().Perm()&^0o750 != 0 {
		t.Errorf("directory: %v, %v", info, err)
	}
}

func TestTheExitCodesKeepTheirValues(t *testing.T) {
	if cli.ExitOK != 0 || cli.ExitFailure != 1 || cli.ExitCannotRun != 2 || cli.ExitUsage != 64 {
		t.Error("consumers' stages key on these exit codes")
	}
}

// readAllowlist reads the repository's allowlist through a root, so the path cannot leave dir.
func readAllowlist(dir string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, readErr := root.ReadFile(cli.DefaultAllowlist)
	return data, errors.Join(readErr, root.Close())
}
