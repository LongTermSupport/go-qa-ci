package astgrep

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/launch"
)

// Binary is the executable name. It is deliberately not `sg`, which on Linux is a different
// program (newgrp).
const Binary = "ast-grep"

// ErrNotInstalled is wrapped by the error Locate returns when the binary is not on PATH.
var ErrNotInstalled = errors.New(Binary + " is not installed")

// Runner runs one ast-grep binary.
type Runner struct {
	// Path is the path of the ast-grep executable.
	Path string
}

// Locate finds ast-grep on PATH.
func Locate() (Runner, error) {
	path, err := launch.Find(Binary)
	if err != nil {
		return Runner{}, fmt.Errorf("%w: %s was not found on PATH", ErrNotInstalled, Binary)
	}
	return Runner{Path: path}, nil
}

// ScanOptions select what a scan runs and over what.
type ScanOptions struct {
	// Rule is a rule file to scan with instead of the project's sgconfig.yml rules.
	Rule string
	// Excludes are globs of files the scan leaves out.
	Excludes []string
	// Paths limit the scan; empty means the whole directory.
	Paths []string
}

// ScanResult is what one scan found and how much it looked at.
type ScanResult struct {
	// Matches are the findings.
	Matches []Match
	// Scanned is the number of files ast-grep scanned, as its own summary counts them.
	Scanned int
}

// reachFlags make a scan read the checkout's own tree: the hidden folders ast-grep skips by
// default are scanned, the ignore files of folders above the checkout are not applied (a project
// copy under an untracked scratch folder is not that folder's ignore list), neither are the user's
// global ignore file and the clone's own exclude file (both are per machine and absent from CI, so
// a local run would judge fewer files than CI's), and the repository's own metadata folder is left
// out. The ignore files inside the checkout still apply.
var reachFlags = []string{
	"--inspect", "summary",
	"--no-ignore", "parent", "--no-ignore", "hidden", "--no-ignore", "global", "--no-ignore", "exclude",
	"--globs", "!.git",
}

// censusFlags turn every ignore rule off, to count the files of the rules' languages the tree
// holds whatever the ignore files say.
var censusFlags = []string{
	"--inspect", "summary",
	"--no-ignore", "hidden", "--no-ignore", "dot", "--no-ignore", "exclude",
	"--no-ignore", "global", "--no-ignore", "parent", "--no-ignore", "vcs",
	"--globs", "!.git",
}

var scannedPattern = regexp.MustCompile(`scannedFileCount=(\d+)`)

// ParseScanned reads the file count from the summary ast-grep prints on stderr under
// --inspect summary. Text without the count means the scan did not report, and is an error.
func ParseScanned(stderr string) (int, error) {
	found := scannedPattern.FindStringSubmatch(stderr)
	if found == nil {
		return 0, fmt.Errorf("%s printed no count of the files it scanned: %q", Binary, strings.TrimSpace(stderr))
	}
	count, err := strconv.Atoi(found[1])
	if err != nil {
		return 0, fmt.Errorf("%s printed a file count that is not a number: %w", Binary, err)
	}
	return count, nil
}

// Scan runs `ast-grep scan` in dir and returns its matches and how many files it scanned. Exit
// status 1 only means that error-severity rules matched; any other failure, or output that is not a
// match list, means the scan did not run.
func (r Runner) Scan(ctx context.Context, dir string, options ScanOptions) (ScanResult, error) {
	args := scanArgs(options, reachFlags)
	stdout, scanned, err := r.scan(ctx, dir, args)
	if err != nil {
		return ScanResult{}, err
	}
	matches, err := ParseMatches([]byte(stdout))
	if err != nil {
		return ScanResult{}, fmt.Errorf("`%s %s`: %w", Binary, strings.Join(args, " "), err)
	}
	for i := range matches {
		matches[i].Path = filepath.ToSlash(filepath.Clean(matches[i].Path))
	}
	return ScanResult{Matches: matches, Scanned: scanned}, nil
}

// Census counts the files a scan with the same rules would look at with every ignore rule off.
// It answers whether a scan that looked at nothing had nothing to look at.
func (r Runner) Census(ctx context.Context, dir string, options ScanOptions) (int, error) {
	options.Paths = nil
	_, scanned, err := r.scan(ctx, dir, scanArgs(options, censusFlags))
	return scanned, err
}

// scan runs one scan command and returns its output and the file count of its summary.
func (r Runner) scan(ctx context.Context, dir string, args []string) (stdout string, scanned int, err error) {
	stdout, stderr, code, err := r.run(ctx, dir, args)
	if err != nil {
		return "", 0, err
	}
	if code != 0 && code != 1 {
		return "", 0, fmt.Errorf("`%s %s` exited with status %d: %s", Binary, strings.Join(args, " "), code, strings.TrimSpace(stderr))
	}
	scanned, err = ParseScanned(stderr)
	if err != nil {
		return "", 0, fmt.Errorf("`%s %s`: %w", Binary, strings.Join(args, " "), err)
	}
	return stdout, scanned, nil
}

func scanArgs(options ScanOptions, flags []string) []string {
	args := []string{"scan", "--json=compact"}
	if options.Rule != "" {
		args = append(args, "--rule", options.Rule)
	}
	for _, glob := range options.Excludes {
		args = append(args, "--globs", "!"+glob)
	}
	args = append(args, flags...)
	return append(args, options.Paths...)
}

// Test runs the project's rule tests (`ast-grep test`, without snapshot tests, which need an
// interactive review) in dir. It returns the combined output and whether they all passed.
func (r Runner) Test(ctx context.Context, dir string) (output string, passed bool, err error) {
	stdout, stderr, code, err := r.run(ctx, dir, []string{"test", "--skip-snapshot-tests"})
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(stdout + stderr), code == 0, nil
}

// run executes the binary in dir; err is set only when it could not be run at all.
func (r Runner) run(ctx context.Context, dir string, args []string) (stdout, stderr string, code int, err error) {
	var out, errOut bytes.Buffer
	cmd, err := launch.Command(ctx, r.Path, args...)
	if err != nil {
		return "", "", 0, fmt.Errorf("running %s: %w", Binary, err)
	}
	cmd.Dir = dir
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		return out.String(), errOut.String(), 0, nil
	case errors.As(runErr, &exitErr):
		return out.String(), errOut.String(), exitErr.ExitCode(), nil
	default:
		return "", "", 0, fmt.Errorf("running %s: %w", Binary, runErr)
	}
}
