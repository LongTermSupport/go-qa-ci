// Package cli is the command-line shell around package bashlimits: the flags, the usage text,
// the output lines and the exit codes of a qa-bash-limits command. A repository's own command is
// a main package that builds an App and calls Run.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/bashlimits"
)

// Exit codes. ExitUsage matches the other QA tools, so the gate speaks as they do.
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 64
)

// ExitCannotRun is the exit code for a gate that could not reach a verdict (git failed, a file
// could not be read, the allowlist is missing, malformed or from another measurer, or its output
// could not be written), as against findings (ExitFailure).
const ExitCannotRun = 2

// DefaultAllowlist is the allowlist's path, relative to the repository root, when --allowlist
// is not given.
const DefaultAllowlist = "scripts/bash-limits.allowlist"

var usage = fmt.Sprintf(`usage: qa-bash-limits [--base REF] [--update | --remeasure | --seed] [--root DIR] [--allowlist PATH]

Checks every bash file git knows against the limits (%d code lines, %d statements, %d
functions, no associative arrays, no interactive UI, no data parsing past one jq call), with the
repository's exemptions and the ratchet allowlist (%s).

  --base REF    compare the allowlist with REF's copy and fail on any entry added or record
                raised (default: the merge-base of HEAD and origin's default branch, so
                commits that are not pushed yet are compared too)
  --update      lower records to the current measurements and drop entries that are within
                limits or whose file is gone; never raises a record, adds an entry, or drops
                one whose file still exists
  --remeasure   rewrite every record at the current measure; only when the measurer version
                in the code is newer than the allowlist's, in the commit that changes it
  --seed        write the first allowlist from the current tree; refuses if it exists
  --root DIR    the repository root, which must be the git top level (default: the git top
                level of the working directory)
  --allowlist   the allowlist path relative to the root (default %s)
`, bashlimits.MaxCodeLines, bashlimits.MaxStmts, bashlimits.MaxFuncs, DefaultAllowlist, DefaultAllowlist)

// App is the qa-bash-limits command: git through Git, the verdict on Out, diagnostics on Err,
// and the repository's exemptions in Policy.
type App struct {
	Git    bashlimits.Git
	Out    io.Writer
	Err    io.Writer
	Policy bashlimits.Policy
}

// options are the parsed command line.
type options struct {
	base, root, allowlist   string
	update, remeasure, seed bool
}

// sink is a writer that remembers its first failed write, so the output can be written plainly
// and the failure reported once: a verdict nobody could read is not a pass.
type sink struct {
	w   io.Writer
	err error
}

func (s *sink) printf(format string, args ...any) {
	if s.err == nil {
		_, s.err = fmt.Fprintf(s.w, format, args...)
	}
}

// Run executes the command in cwd with args (the command line without the program name) and
// returns its exit code.
func (a *App) Run(ctx context.Context, cwd string, args []string) int {
	out, errOut := &sink{w: a.Out}, &sink{w: a.Err}
	code := a.run(ctx, cwd, args, out, errOut)
	if out.err != nil || errOut.err != nil {
		return ExitCannotRun
	}
	return code
}

func (a *App) run(ctx context.Context, cwd string, args []string, out, errOut *sink) int {
	opts, code, done := parse(args, errOut)
	if done {
		return code
	}
	res, err := bashlimits.Run(ctx, a.Git, bashlimits.Options{
		Root: opts.root, Dir: cwd, Allowlist: opts.allowlist, Base: opts.base, Policy: a.Policy,
	}, modeOf(opts))
	if refused, isRefusal := errors.AsType[*bashlimits.SeedRefusedError](err); isRefusal {
		errOut.printf("✗ bash-limits: %v\n", refused)
		return ExitFailure
	}
	if err != nil {
		errOut.printf("✗ bash-limits: %v\n", err)
		return ExitCannotRun
	}
	for _, note := range res.Notes {
		errOut.printf("bash-limits: %s\n", note)
	}
	if len(res.Findings) > 0 {
		for _, f := range res.Findings {
			errOut.printf("✗ bash-limits: %s\n", f.Msg)
		}
		errOut.printf("✗ bash-limits: %d finding(s). Tooling is Go; bash is for very small helpers; a masked substitution is the rule %s.\n", len(res.Findings), bashlimits.MaskedRuleID)
		return ExitFailure
	}
	if rest, seeded := strings.CutPrefix(res.Verdict, "seeded:"); seeded {
		out.printf("BASH-LIMITS-SEEDED%s\n", rest)
		return ExitOK
	}
	out.printf("BASH-LIMITS-OK %s\n", res.Verdict)
	return ExitOK
}

func modeOf(o options) bashlimits.Mode {
	switch {
	case o.seed:
		return bashlimits.ModeSeed
	case o.update:
		return bashlimits.ModeUpdate
	case o.remeasure:
		return bashlimits.ModeRemeasure
	}
	return bashlimits.ModeCheck
}

// parse reads the command line; done means the exit code is final (help or a usage error).
func parse(args []string, errOut *sink) (opts options, code int, done bool) {
	flags := flag.NewFlagSet("qa-bash-limits", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&opts.base, "base", "", "")
	flags.StringVar(&opts.root, "root", "", "")
	flags.StringVar(&opts.allowlist, "allowlist", DefaultAllowlist, "")
	flags.BoolVar(&opts.update, "update", false, "")
	flags.BoolVar(&opts.remeasure, "remeasure", false, "")
	flags.BoolVar(&opts.seed, "seed", false, "")
	err := flags.Parse(args)
	modes := 0
	for _, on := range []bool{opts.update, opts.remeasure, opts.seed} {
		if on {
			modes++
		}
	}
	usageError := func(msg string) (options, int, bool) {
		errOut.printf("✗ bash-limits: %s\n\n%s", msg, usage)
		return opts, ExitUsage, true
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		errOut.printf("%s", usage)
		return opts, ExitOK, true
	case err != nil:
		return usageError(err.Error())
	case flags.NArg() > 0:
		return usageError("unexpected argument " + flags.Arg(0))
	case modes > 1:
		return usageError("--update, --remeasure and --seed are different modes")
	case !filepath.IsLocal(opts.allowlist):
		return usageError("--allowlist is a path inside the repository")
	}
	return opts, ExitOK, false
}
