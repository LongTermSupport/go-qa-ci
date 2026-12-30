package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
	"github.com/LongTermSupport/go-qa-ci/placeholders"
)

const (
	scanner = "gitleaks"
	// gitComplaint marks the lines gitleaks logs for what git wrote to stderr.
	gitComplaint = "[git] "
	// scanLogOpts is put before the range in what gitleaks passes to git log. gitleaks reads what git
	// log prints, so the user's settings must not change it (colour, a textconv driver, the path
	// prefixes), a file git takes for binary must show its lines, and a merge must show the lines it
	// adds itself; git log leaves both out unasked. A first commit must show its files too, which
	// log.showRoot turns off. gitleaks takes a finding's commit from the header above its lines,
	// which format.pretty and log.date change and log.abbrevCommit shortens. With log.showSignature
	// git says on stderr what it cannot verify, which is taken for a log that failed.
	scanLogOpts = "--log-opts=--no-color --no-textconv --text --src-prefix=a/ --dst-prefix=" + scanDstPrefix +
		" --diff-merges=remerge --root --pretty=medium --date=default --no-abbrev-commit --no-show-signature "
	// scanDstPrefix is a folder name no project has, so a path that still starts with it is one
	// gitleaks did not take it off.
	scanDstPrefix = "go-qa-dst/"
	// scanFoundCode is the status gitleaks is told to exit with on a finding. It gives 1 to its own
	// failures, which must not read as a finding.
	scanFoundCode  = 3
	scanConfigMode = 0o600
	scanDirMode    = 0o700
	shortCommit    = 12
	originHead     = "refs/remotes/origin/HEAD"
	allRefs        = "--all"
)

// scanSuppressionFiles would let a project hide a finding; scripts/secret-scan.sh refuses them too.
var scanSuppressionFiles = []string{".gitleaks.toml", ".gitleaksignore"}

// scanFinding is what go-qa prints of a finding. The report's matched text is never read.
type scanFinding struct {
	RuleID    string
	File      string
	Commit    string
	StartLine int
}

// runSecretScan is `go-qa secret-scan [--range REVISIONS | --all]`: gitleaks over commits of the
// repository, with the flags and the one configuration of scripts/secret-scan.sh. It exits 0 when
// nothing was found, 1 on a finding, and 2 when the scan could not be run.
func runSecretScan(root string, args []string, newToolchain ToolchainFactory, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("go-qa secret-scan", flag.ContinueOnError)
	flags.SetOutput(stderr)
	revisions := flags.String("range", "", "the commits to scan, as git reads them (default: origin's default branch..HEAD)")
	all := flags.Bool("all", false, "scan every commit reachable from any ref, as CI does")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return ExitOK
		}
		return ExitUsage
	}
	if flags.NArg() > 0 {
		return emit(stderr, ExitUsage, "go-qa secret-scan: unexpected argument %q (a range is given with --range)", flags.Arg(0))
	}
	if *all && *revisions != "" {
		return emit(stderr, ExitUsage, "go-qa secret-scan: --range and --all name different commits; use one")
	}
	ctx := context.Background()
	findings, scanned, commits, err := scanCommits(ctx, root, *revisions, *all, newToolchain, stderr)
	// What was found before a scan failed is still reported.
	inMessage := false
	for _, f := range findings {
		where := fmt.Sprintf("commit %.*s", shortCommit, f.Commit)
		if f.Commit == "" {
			where = "a commit gitleaks did not name"
		}
		code := emit(stderr, ExitFailure, "go-qa secret-scan: %s at %s:%d in %s", f.RuleID, f.File, f.StartLine, where)
		if code != ExitFailure {
			return code
		}
		inMessage = inMessage || f.File == messageFile
	}
	if err != nil {
		return emit(stderr, ExitUsage, "go-qa secret-scan: the scan did not run: %v", err)
	}
	if !scanned {
		return emit(stdout, ExitOK, "go-qa secret-scan: no commit in %s: nothing to scan", commits)
	}
	if len(findings) == 0 {
		return emit(stdout, ExitOK, "go-qa secret-scan: clean (%s)", commits)
	}
	advice := "take each value out of the commit that added it before it is pushed"
	if inMessage {
		advice += "; for a commit message, reword the message before the push, and where it is pushed already rotate the value (--all goes on reporting it)"
	}
	return emit(stderr, ExitFailure, "go-qa secret-scan: %d finding(s) in %s; %s", len(findings), commits, advice)
}

// scanCommits resolves what to scan and scans it. scanned is false when the range holds no commit.
func scanCommits(ctx context.Context, root, revisions string, all bool, newToolchain ToolchainFactory, stderr io.Writer) (
	findings []scanFinding, scanned bool, commits string, err error,
) {
	top, err := gitOutput(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, false, "", err
	}
	if err = refuseSuppressionFiles(top); err != nil {
		return nil, false, "", err
	}
	commits = allRefs
	if !all {
		if commits, err = scanRange(ctx, top, revisions); err != nil {
			return nil, false, "", err
		}
		count, countErr := gitOutput(ctx, top, "rev-list", "--count", "--end-of-options", commits, "--")
		if countErr != nil {
			return nil, false, "", fmt.Errorf("%q is not a range git can read: %w", commits, countErr)
		}
		if count == "0" {
			return nil, false, commits, nil
		}
	}
	if err = noteUnreadMerges(ctx, top, commits, all, stderr); err != nil {
		return nil, false, "", err
	}
	if err = ensureTools(ctx, newToolchain, []string{scanner}, stderr); err != nil {
		return nil, false, "", err
	}
	if err = runners.Locate(scanner); err != nil {
		return nil, false, "", err
	}
	findings, err = runGitleaks(ctx, top, commits)
	if err == nil {
		findings, err = mendMergeFindings(ctx, top, commits, all, findings)
	}
	if err == nil {
		var inMessages []scanFinding
		inMessages, err = scanMessages(ctx, top, commits, all)
		findings = append(findings, inMessages...)
	}
	return findings, true, commits, err
}

// noteUnreadMerges says how many commits of the range are merges of more than two parents: git has
// no automatic merge to compare those with, so what they add themselves is not scanned.
func noteUnreadMerges(ctx context.Context, top, commits string, all bool, stderr io.Writer) error {
	args := []string{"rev-list", "--count", "--min-parents=3"}
	if !all {
		args = append(args, "--end-of-options")
	}
	count, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return err
	}
	if count == "0" {
		return nil
	}
	if code := emit(stderr, ExitOK, "go-qa secret-scan: warning: %s merge(s) of more than two parents in %s: what they add themselves is not scanned",
		count, commits); code != ExitOK {
		return errors.New("the warning about unread merges could not be written")
	}
	return nil
}

// mendMergeFindings repairs what gitleaks makes of the line git writes into the diff of a file a
// merge had to resolve. It then keeps the diff's prefix on the path, and where the line holds the
// word "commit" (a file's name, a commit's subject) it loses the commit too.
func mendMergeFindings(ctx context.Context, top, commits string, all bool, findings []scanFinding) ([]scanFinding, error) {
	var named, unnamed []scanFinding
	for _, f := range findings {
		f.File = strings.TrimPrefix(f.File, scanDstPrefix)
		if f.Commit == "" {
			unnamed = append(unnamed, f)
		} else {
			named = append(named, f)
		}
	}
	if len(unnamed) == 0 {
		return named, nil
	}
	// Only a merge has such a line, so a scan of each merge alone says which one a finding is in.
	args := []string{"rev-list", "--min-parents=2", "--max-parents=2"}
	if !all {
		args = append(args, "--end-of-options")
	}
	// Where that fails, what the scan of the range found is still returned, with the error.
	merges, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return append(named, unnamed...), err
	}
	var attributed []scanFinding
	for _, merge := range strings.Fields(merges) {
		alone, err := runGitleaks(ctx, top, "--no-walk "+merge)
		if err != nil {
			return append(named, unnamed...), err
		}
		for _, f := range alone {
			if f.Commit != "" {
				continue
			}
			f.File, f.Commit = strings.TrimPrefix(f.File, scanDstPrefix), merge
			attributed = append(attributed, f)
		}
	}
	// A finding is better listed twice than lost.
	if len(attributed) < len(unnamed) {
		attributed = append(attributed, unnamed...)
	}
	return append(named, attributed...), nil
}

// scanRange is the range asked for, or what HEAD adds to origin's default branch. gitleaks splits
// what it passes to git log on spaces, so a range is one word, and it is never an option.
func scanRange(ctx context.Context, top, revisions string) (string, error) {
	if revisions == "" {
		ref, err := gitOutput(ctx, top, "symbolic-ref", "--quiet", originHead)
		if err != nil {
			return "", fmt.Errorf("origin names no default branch here (%w): give the commits with --range", err)
		}
		// The full name: a local branch may be called origin/main too.
		return ref + "..HEAD", nil
	}
	if strings.HasPrefix(revisions, "-") || strings.ContainsFunc(revisions, unicode.IsSpace) {
		return "", fmt.Errorf("%q is not a range: give one word such as origin/main..HEAD", revisions)
	}
	return revisions, nil
}

func refuseSuppressionFiles(top string) error {
	for _, name := range scanSuppressionFiles {
		_, err := os.Lstat(filepath.Join(top, name))
		if err == nil {
			return fmt.Errorf("%s is not allowed: it would let findings be suppressed", name)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("looking for %s: %w", name, err)
		}
	}
	return nil
}

// withScanner calls scan with a working directory and the flags every scan has. The configuration
// (the default rules plus the placeholder allowlist built into go-qa) and an empty ignore directory
// are written there, outside the repository, so nothing in it can shadow them.
func withScanner(scan func(work string, flags []string) error) (err error) {
	list, err := placeholders.Load()
	if err != nil {
		return fmt.Errorf("the placeholder list built into go-qa: %w", err)
	}
	work, err := os.MkdirTemp("", "go-qa-gitleaks-")
	if err != nil {
		return fmt.Errorf("a working directory: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()
	configPath, ignorePath := filepath.Join(work, "gitleaks.toml"), filepath.Join(work, "ignore")
	if err = os.Mkdir(ignorePath, scanDirMode); err != nil {
		return fmt.Errorf("a working directory: %w", err)
	}
	if err = os.WriteFile(configPath, list.GitleaksConfig(), scanConfigMode); err != nil {
		return fmt.Errorf("writing the scan configuration: %w", err)
	}
	return scan(work, []string{
		"--no-banner", "--redact", "--ignore-gitleaks-allow",
		"--gitleaks-ignore-path", ignorePath, "--config", configPath,
		"--exit-code", fmt.Sprint(scanFoundCode), "--report-format", "json", "--report-path", "-",
	})
}

// runGitleaks scans what commits of the repository at top add to files.
func runGitleaks(ctx context.Context, top, commits string) (findings []scanFinding, err error) {
	err = withScanner(func(work string, flags []string) error {
		var scanErr error
		findings, scanErr = scanDiffs(ctx, top, commits, work, flags)
		return scanErr
	})
	if err != nil {
		return nil, err
	}
	return findings, nil
}

// scanDiffs is runGitleaks in its working directory.
func scanDiffs(ctx context.Context, top, commits, work string, flags []string) ([]scanFinding, error) {
	// git's own record of each process it ran: gitleaks does not tell a log that ended from one
	// that was killed or failed without a word.
	tracePath := filepath.Join(work, "git-trace")
	env := append(append(gitleaksSettingsCleared(os.Environ()), "GIT_TRACE2_EVENT="+tracePath), asPushed...)
	out, err := runners.CaptureEnv(ctx, top, env, scanner,
		append(append([]string{"git"}, flags...), scanLogOpts+commits, top)...)
	if err != nil {
		return nil, err
	}
	// gitleaks logs what git writes to stderr, stops reading and may still report nothing found.
	for line := range strings.Lines(out.Stderr) {
		if strings.Contains(line, gitComplaint) {
			return nil, fmt.Errorf("git failed while gitleaks was reading it: %s", strings.TrimSpace(line))
		}
	}
	if out.Code != 0 && out.Code != scanFoundCode {
		return nil, fmt.Errorf("gitleaks exited with status %d: %s", out.Code, strings.TrimSpace(out.Stderr))
	}
	if err = logFinished(tracePath); err != nil {
		return nil, err
	}
	if out.Code == 0 {
		return nil, nil
	}
	return parseScanReport(out.Stdout)
}

// traceEvent is what this reads of a line of git's event trace.
type traceEvent struct {
	Event string
	SID   string
	Argv  []string
	Code  int
}

// logFinished fails unless the trace records the log gitleaks read, and records each such log as
// ending in success. A process that was killed records no exit.
func logFinished(tracePath string) (err error) {
	trace, err := os.Open(filepath.Clean(tracePath))
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("git recorded no log for gitleaks to read")
	}
	if err != nil {
		return fmt.Errorf("reading git's trace: %w", err)
	}
	defer func() { err = errors.Join(err, trace.Close()) }()
	finished := map[string]bool{}
	for decoder := json.NewDecoder(trace); ; {
		var event traceEvent
		if decodeErr := decoder.Decode(&event); errors.Is(decodeErr, io.EOF) {
			break
		} else if decodeErr != nil {
			return fmt.Errorf("reading git's trace: %w", decodeErr)
		}
		switch _, isLog := finished[event.SID]; {
		case event.Event == "start" && slices.Contains(event.Argv, "log") && slices.Contains(event.Argv, "-p"):
			finished[event.SID] = false
		case event.Event == "exit" && isLog && event.Code == 0:
			finished[event.SID] = true
		}
	}
	if len(finished) == 0 {
		return errors.New("git recorded no log for gitleaks to read")
	}
	for _, ended := range finished {
		if !ended {
			return errors.New("git log was killed or failed while gitleaks was reading it")
		}
	}
	return nil
}

// parseScanReport reads the report of a scan that found something, so an empty one is a failure.
func parseScanReport(report string) ([]scanFinding, error) {
	var findings []scanFinding
	if err := json.Unmarshal([]byte(report), &findings); err != nil {
		return nil, fmt.Errorf("gitleaks reported a finding and its report cannot be read: %w", err)
	}
	if len(findings) == 0 {
		return nil, errors.New("gitleaks reported a finding and its report names none")
	}
	return findings, nil
}

// gitleaksSettingsCleared is the KEY= entries that empty each GITLEAKS_ setting of env.
func gitleaksSettingsCleared(env []string) []string {
	var cleared []string
	for _, entry := range env {
		if name, _, found := strings.Cut(entry, "="); found && strings.HasPrefix(name, "GITLEAKS_") {
			cleared = append(cleared, name+"=")
		}
	}
	return cleared
}

// asPushed has git read each commit and its parents as a push sends them: not what git replace shows
// in a commit's place, nor the parents a graft gives it. The graft file named cannot exist, and git
// says nothing of one that does not.
var asPushed = []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=/dev/null/no-grafts"}

// gitOutput is what a git command run in dir prints, trimmed; a failing command is an error.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := runners.CaptureEnv(ctx, dir, asPushed, "git", args...)
	if err != nil {
		return "", err
	}
	if out.Code != 0 {
		return "", fmt.Errorf("git %s exited with status %d: %s", args[0], out.Code, strings.TrimSpace(out.Stderr))
	}
	return strings.TrimSpace(out.Stdout), nil
}
