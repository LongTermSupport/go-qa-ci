// Package bashlimits is the QA gate behind the rule "tooling is Go; bash only for very small
// helpers": it measures every bash file git knows against limits, exempts the kinds of file where
// bash is not the thing being judged (Policy), and holds the files already over a limit to an
// allowlist that may only shrink.
//
// # Using it
//
// Run takes Options (the root, the allowlist path, the base ref, the Policy, the command's
// Program name) and a Mode (check, update, remeasure or seed) over a Git (OSGit runs git through
// os/exec), and returns a Result whose Findings are what the gate objects to. The command-line
// shell, with the flags and exit codes of a qa-bash-limits stage, is package bashlimits/cli.
//
// Import it from the module that runs the QA stage, not a main module: it needs Go 1.26, and the
// requirements of go-qa-ci's module become the importing module's. It imports the standard
// library and the bash parser mvdan.cc/sh/v3, nothing else. Everything exported here is the
// supported surface; the measurer behind it is not exported.
package bashlimits

import (
	"context"

	core "github.com/LongTermSupport/go-qa-ci/internal/bashlimitscore"
)

// Mode is what a run does with the allowlist.
type Mode = core.Mode

// The modes: a check judges and writes nothing; update lowers records and drops entries that are
// within limits or whose file is gone (never raising a record or adding an entry); remeasure
// rewrites every record at the current measure, in the commit that raises MeasurerVersion; seed
// writes the first allowlist and refuses if one exists.
const (
	ModeCheck     = core.ModeCheck
	ModeUpdate    = core.ModeUpdate
	ModeRemeasure = core.ModeRemeasure
	ModeSeed      = core.ModeSeed
)

// Exemption is one reviewed exemption: a path pattern (one ending in "/" covers every file below
// that directory; any other is matched against the whole path, "*" and "[...]" within one segment),
// the reason, whether it marks test code, and whether its files are left unjudged by every rule.
type Exemption = core.Exemption

// Policy is a repository's reviewed exemptions: the kinds of file the limits do not judge, and
// the single files a hooks daemon deploys and overwrites on every upgrade (each an exact path,
// counted only while a hooks-daemon upgrade commit in the history names it).
type Policy struct {
	Exemptions  []Exemption
	DaemonOwned []Exemption
}

func (p Policy) core() core.Policy {
	return core.Policy{Exemptions: p.Exemptions, DaemonOwned: p.DaemonOwned}
}

// Validate reports a table Run would refuse: a malformed pattern, an exemption with no reason, a
// daemon-owned entry that is not one exact repository path. A repository tests its own table with it.
func (p Policy) Validate() error { return p.core().Validate() }

// ExemptionFor reports whether path is exempt and the reason: a daemon-owned file by exact path,
// else the first exemption whose pattern matches. An error is a malformed pattern.
func (p Policy) ExemptionFor(path string) (reason string, exempt bool, err error) {
	return p.core().ExemptionFor(path)
}

// IsDaemonOwned reports whether path is exactly one of the daemon-owned files.
func (p Policy) IsDaemonOwned(path string) bool { return p.core().IsDaemonOwned(path) }

// IsTestCode reports whether path is exempt as test code (an Exemption with Tests set).
func (p Policy) IsTestCode(path string) bool { return p.core().IsTestCode(path) }

// Options is one run.
type Options struct {
	// Root is the repository root, which must be the git top level; empty means the git top
	// level of Dir.
	Root string
	// Dir is where the run starts when Root is empty.
	Dir string
	// Allowlist is the allowlist's path relative to the root.
	Allowlist string
	// Base is the ref the allowlist is compared with; empty means the merge-base of HEAD and
	// origin's default branch.
	Base string
	// Policy is the repository's reviewed exemptions.
	Policy Policy
	// Program is the command that rewrites the allowlist, as the messages and the header of a
	// written allowlist name it. Empty is "go-qa bash-limits".
	Program string
	// SeedBaseline judges a base that has no allowlist against what a seed would write now.
	// Off, the gate fails closed: only an empty list passes against such a base.
	SeedBaseline bool
}

// Finding is one thing the gate objects to, with the kind that classes it (the Kind constants).
type Finding = core.Finding

// Result is what a run found and said: Findings (none means a pass), Notes, and the Verdict line;
// a seed sets Seeded, SeedCount and SeedPath.
type Result = core.Result

// Git, OSGit, RefusedError and SeedRefusedError are aliases on purpose: errors.AsType and interface
// satisfaction need the identity of the types Run returns and takes, so they must not become
// distinct types.

// Git runs git in a directory and returns its standard output.
type Git = core.Git

// OSGit runs the git on PATH through os/exec.
type OSGit = core.OSGit

// RefusedError is git running and exiting non-zero, as against git being unable to start.
type RefusedError = core.RefusedError

// SeedRefusedError is a seed that found an allowlist already there.
type SeedRefusedError = core.SeedRefusedError

// The kinds of Finding.
const (
	KindBreach    = core.KindBreach
	KindGrew      = core.KindGrew
	KindTighten   = core.KindTighten
	KindWithin    = core.KindWithin
	KindStale     = core.KindStale
	KindOrphan    = core.KindOrphan
	KindAdded     = core.KindAdded
	KindRaised    = core.KindRaised
	KindDropped   = core.KindDropped
	KindMeasure   = core.KindMeasure
	KindUnshipped = core.KindUnshipped
	KindMasked    = core.KindMasked
)

// The limits, the measurer's version (an allowlist records the one it was written with) and the
// identifier of the masked-substitution rule.
const (
	MaxCodeLines    = core.MaxCodeLines
	MaxFuncs        = core.MaxFuncs
	MaxStmts        = core.MaxStmts
	MeasurerVersion = core.MeasurerVersion
	MaskedRuleID    = core.MaskedRuleID
)

// Run executes one mode. An error means the run could not reach a verdict (git failed, a file
// could not be read, the allowlist is missing or from another measurer, a seed or rewrite could
// not be written); findings are a verdict and come in the Result.
func Run(ctx context.Context, git Git, opts Options, mode Mode) (Result, error) {
	return core.Run(ctx, git, core.Options{
		Root: opts.Root, Dir: opts.Dir, Allowlist: opts.Allowlist, Base: opts.Base,
		Policy:  opts.Policy.core(),
		Program: opts.Program, SeedBaseline: opts.SeedBaseline,
	}, mode)
}
