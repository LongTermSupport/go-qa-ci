// Package config loads qa/go-qa.toml: built-in defaults overridden by the project file, with
// unknown keys rejected so that a misspelt setting can never silently do nothing.
package config

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/stage"
)

// DefaultPath is the project configuration file, relative to the root.
const DefaultPath = "qa/go-qa.toml"

// Config is the effective configuration after the defaults are overridden. The README
// "Configuration" section states every default; a test keeps the two equal.
type Config struct {
	// DocsDir holds project-authored rule pages (<id>.md).
	DocsDir string `toml:"docs_dir"`
	// ScanExclude lists globs, relative to the root, excluded from the source scans.
	ScanExclude []string `toml:"scan_exclude"`
	// Modules lists further Go modules, go.work members too, each checked in its own directory.
	Modules []string `toml:"modules"`
	// ModulesLeftOut are the modules no step is to check, each with its reason; any other module
	// that is not listed is a finding.
	ModulesLeftOut []LeftOutModule `toml:"modules_left_out"`
	// Summary configures the generated agent summary region.
	Summary Summary `toml:"summary"`
	// Analyzers configures the analyzers detector.
	Analyzers Analyzers `toml:"analyzers"`
	// Mutants configures mutation testing.
	Mutants Mutants `toml:"mutants"`
	// Stages are the project's own defences and runners, run in the phase each names.
	Stages []stage.Stage `toml:"stage"`
	// Resolvers document identifiers no listing names, such as the codes of a linter a stage runs.
	Resolvers []Resolver `toml:"resolver"`
	// Record is the project record location and its anti-bloat policy: `record = "<path>"` or a
	// [record] table.
	Record RecordPolicy `toml:"record"`
	// Coverage configures the coverage gate.
	Coverage Coverage `toml:"coverage"`
	// Test configures how the test step runs the tests.
	Test Test `toml:"test"`
	// Tools holds one switch per tool.
	Tools Tools `toml:"tools"`
	// AstGrep configures the ast-grep detector.
	AstGrep AstGrep `toml:"ast_grep"`
	// GoDeps configures the go-deps detector.
	GoDeps GoDeps `toml:"go_deps"`
	// BashLimits configures the bash-limits detector.
	BashLimits BashLimits `toml:"bash_limits"`
}

// LeftOutModule names modules no step is to check.
type LeftOutModule struct {
	// Path is a glob on module directories, relative to the root.
	Path string `toml:"path"`
	// Reason says why they are not checked.
	Reason string `toml:"reason"`
}

// GoDeps configures the go-deps detector.
type GoDeps struct {
	// Allowlist is the dependency allowlist, relative to each Go module's directory.
	Allowlist string `toml:"allowlist"`
}

// BashLimits configures the bash-limits detector: bash is held to small-helper limits, with a
// ratchet allowlist for the files already over them.
type BashLimits struct {
	// Allowlist is the ratchet allowlist, relative to the root.
	Allowlist string `toml:"allowlist"`
	// Base is the ref the allowlist is compared with; empty means the merge-base of HEAD and
	// origin's default branch.
	Base string `toml:"base"`
	// Exempt are the kinds of file the limits do not judge, each with its reason.
	Exempt []BashExemption `toml:"exempt"`
	// DaemonOwned are single files a hooks daemon deploys and overwrites on every upgrade; each
	// counts only while an upgrade commit in the history names it.
	DaemonOwned []BashDaemonOwned `toml:"daemon_owned"`
}

// BashExemption is a [[bash_limits.exempt]] entry. A pattern ending in "/" covers every file
// below that directory; any other is matched against the whole path; "*" and "[...]" match
// within one path segment.
type BashExemption struct {
	// Pattern is the path or directory the entry exempts.
	Pattern string `toml:"pattern"`
	// Reason says why the files are not judged.
	Reason string `toml:"reason"`
	// Tests marks test code: an allowlist row for such a file may be dropped where the file stands.
	Tests bool `toml:"tests"`
	// Unjudged marks bash no rule of the gate judges (vendored, daemon-owned, rule fixtures).
	Unjudged bool `toml:"unjudged"`
}

// BashDaemonOwned is a [[bash_limits.daemon_owned]] entry: one exact file path.
type BashDaemonOwned struct {
	// Path is the file, relative to the root.
	Path string `toml:"path"`
	// Reason says why the daemon owns the file.
	Reason string `toml:"reason"`
}

// Resolver is a [[resolver]] entry: the documentation of every identifier matching a glob.
type Resolver struct {
	// Matches is a glob over identifiers.
	Matches string `toml:"matches"`
	// Text is the documentation; {id} stands for the identifier.
	Text string `toml:"text"`
}

// Analyzers configures the analyzers detector.
type Analyzers struct {
	// Driver is the project's analyzer driver: a package pattern inside Module (the root when
	// Module is empty), "./..." style, whose main calls driver.Main with the project's analyzers.
	// Empty means go-qa itself is the vet tool, with the analyzers bundled in it.
	Driver string `toml:"driver"`
	// Module is the directory, relative to the root, of the Go module holding the driver. Set it
	// when the project's rules live in a nested module, so the dependencies they bring stay out of
	// the go.mod of the project's own binaries. Empty means the driver is in the root module.
	Module string `toml:"module"`
}

// BuildDir is the directory the driver is built in: the module's, or the root.
func (a Analyzers) BuildDir(root string) string {
	if a.Module == "" {
		return root
	}
	return filepath.Join(root, filepath.FromSlash(a.Module))
}

// TestModules lists the module directories the test and coverage steps run in: the root (""), the
// further modules the configuration names, and the module holding the analyzer driver when it is
// a nested one not already named. A project keeps its own rules there, and a module whose tests
// never run lets a broken rule pass; the other steps still cover only Modules.
func (c Config) TestModules() []string {
	out := append([]string{""}, c.Modules...)
	module := path.Clean(c.Analyzers.Module)
	if c.Analyzers.Module == "" || module == "." || strings.HasPrefix(module, "..") {
		return out
	}
	for _, named := range out {
		if path.Clean(named) == module {
			return out
		}
	}
	return append(out, module)
}

// RecordPolicy is the [record] table: where the project record lives and how large it may grow.
type RecordPolicy struct {
	// Path of the project record, relative to the root.
	Path string `toml:"path"`
	// Deciders are the people who sign the ratchet, mark entries human and co-sign.
	Deciders []string `toml:"deciders"`
	// HistoryBase is the git ref whose merge base supplies the previous record.
	HistoryBase string `toml:"history_base"`
	// Trust maps authoring models to tiers and sets each tier's limits.
	Trust Trust `toml:"trust"`
	// MaxTotal caps the number of exceptions.
	MaxTotal int `toml:"max_total"`
	// MaxPerRule caps the exceptions for one rule id.
	MaxPerRule int `toml:"max_per_rule"`
	// MaxPolicy caps broad (glob) exceptions marked policy = true.
	MaxPolicy int `toml:"max_policy"`
	// MaxReviewDays is the longest decided_on to review_by gap, for any tier.
	MaxReviewDays int `toml:"max_review_days"`
}

// Trust is the [record.trust] table.
type Trust struct {
	// Models maps a model id prefix to a tier.
	Models map[string]Tier `toml:"models"`
	// Human, High, Medium and Low are the per-tier limits.
	Human  TierLimits `toml:"human"`
	High   TierLimits `toml:"high"`
	Medium TierLimits `toml:"medium"`
	Low    TierLimits `toml:"low"`
	// Cosign lists rule categories that need a decider below a tier.
	Cosign []Cosign `toml:"cosign"`
}

// TierLimits are one tier's limits; nil falls back to the record-wide cap.
type TierLimits struct {
	// MaxReviewDays is the tier's review horizon in days.
	MaxReviewDays *int `toml:"max_review_days"`
	// MaxCount is the number of entries the tier may hold.
	MaxCount *int `toml:"max_count"`
}

// Cosign is a rule category whose exceptions need a human decider when written below MinTier.
type Cosign struct {
	// MinTier is the lowest tier that may decide alone.
	MinTier Tier `toml:"min_tier"`
	// Rules are rule id globs.
	Rules []string `toml:"rules"`
}

// Summary configures the agent summary region.
type Summary struct {
	// File receives the generated region; empty disables the summary check.
	File string `toml:"file"`
	// FixHeadings name the project-page section whose first paragraph the summary quotes.
	FixHeadings []string `toml:"fix_headings"`
}

// Tools holds one on/off switch per tool of the catalogue.
type Tools struct {
	Fmt         bool `toml:"fmt"`
	Record      bool `toml:"record"`
	Suppression bool `toml:"suppression"`
	Summary     bool `toml:"summary"`
	Docs        bool `toml:"docs"`
	CI          bool `toml:"ci"`
	AstGrep     bool `toml:"ast_grep"`
	Golangci    bool `toml:"golangci"`
	Analyzers   bool `toml:"analyzers"`
	Deadcode    bool `toml:"deadcode"`
	Vuln        bool `toml:"vuln"`
	Mod         bool `toml:"mod"`
	Build       bool `toml:"build"`
	Test        bool `toml:"test"`
	Coverage    bool `toml:"coverage"`
	Mutants     bool `toml:"mutants"`
	GoDeps      bool `toml:"go_deps"`
	BashLimits  bool `toml:"bash_limits"`
}

// AstGrep configures the ast-grep detector.
type AstGrep struct {
	// Bundled runs the bundled gqaci.ast.* pack beside the project's own rules.
	Bundled bool `toml:"bundled"`
}

// Coverage configures the coverage gate.
type Coverage struct {
	// FailUnderStatements is the minimum percentage of statements covered.
	FailUnderStatements int `toml:"fail_under_statements"`
	// PerPackage also judges each package on its own against FailUnderStatements: the package's
	// own tests, its own statements. The whole-suite figure counts a test of one package that
	// reaches the code of another, so a package no test of its own covers can pass behind the
	// total. Off by default, so the gate judges the total only, as before. It takes one more go test
	// run, without the race detector, over the packages the run measures.
	PerPackage bool `toml:"per_package"`
}

// Test configures how the test and coverage steps run the tests.
type Test struct {
	// Cache lets Go answer a test whose inputs did not change from its test cache, in a local
	// run. False reruns every test, uncached and shuffled, as `go-qa run --no-cache` does for one
	// run and every CI run (`--ci`) does always.
	Cache bool `toml:"cache"`
	// Timeout is go test's -timeout for the test and coverage steps, a Go duration such as "30m".
	// Empty leaves go's default of 10 minutes, which a legitimately heavy suite can outrun on a
	// small runner.
	Timeout string `toml:"timeout"`
	// PackageParallelism is go test's -p, how many packages run at once, for the test and coverage
	// steps (and each shard). 0 leaves go's default, GOMAXPROCS. A loaded or small machine sets it
	// lower so packages that pass alone do not time out together. It is on the command line, so it
	// wins over a -p in GOFLAGS.
	PackageParallelism int `toml:"package_parallelism"`
	// TestParallelism is go test's -parallel, how many tests of one package run at once. 0 leaves
	// go's default, GOMAXPROCS.
	TestParallelism int `toml:"test_parallelism"`
	// SlowPackages is what the test step does with a package whose test time is over a third of
	// the go test limit in effect: report prints it and passes, block fails the run.
	SlowPackages SlowMode `toml:"slow_packages"`
	// Reads declares the files outside a package that its tests read, which run --changed cannot
	// tell from the diff.
	Reads []TestRead `toml:"reads"`
}

// ChangedReads is the declarations as the diff selection and the check take them.
func (t Test) ChangedReads() []changed.Read {
	reads := make([]changed.Read, len(t.Reads))
	for i, read := range t.Reads {
		reads[i] = changed.Read{Files: read.Files, Packages: read.Packages}
	}
	return reads
}

// TestRead is one declaration that packages' tests read files.
type TestRead struct {
	// Files are path patterns relative to the project root.
	Files []string `toml:"files"`
	// Packages are package directories relative to the root; one ending in "/..." names every
	// package at or below it.
	Packages []string `toml:"packages"`
}

// SlowMode is what the test step does with a package whose test time is over the share of the
// go test limit.
type SlowMode string

// The slow-package modes.
const (
	SlowReport SlowMode = "report"
	SlowBlock  SlowMode = "block"
)

// Valid reports whether m is one of the modes.
func (m SlowMode) Valid() bool {
	return m == SlowReport || m == SlowBlock
}

// Mutants configures mutation testing.
type Mutants struct {
	// Mode selects which code is mutated.
	Mode MutantsMode `toml:"mode"`
	// Base is the git ref diff mode compares against.
	Base string `toml:"base"`
	// ThresholdEfficacy is the least percentage of mutants the tests must kill.
	ThresholdEfficacy int `toml:"threshold_efficacy"`
	// Workers bounds how many mutants gremlins tests at once; 0 keeps its default, one per CPU.
	Workers int `toml:"workers"`
}

// MutantsMode selects which code is mutated.
type MutantsMode string

// The mutation modes.
const (
	MutantsOff  MutantsMode = "off"
	MutantsDiff MutantsMode = "diff"
	MutantsFull MutantsMode = "full"
)

// Valid reports whether m is one of the modes.
func (m MutantsMode) Valid() bool {
	return m == MutantsOff || m == MutantsDiff || m == MutantsFull
}

// Tier is a trust tier of the record.
type Tier string

// The trust tiers, from most to least trusted, and Unknown for an unmapped model.
const (
	TierHuman   Tier = "human"
	TierHigh    Tier = "high"
	TierMedium  Tier = "medium"
	TierLow     Tier = "low"
	TierUnknown Tier = "unknown"
)

// Valid reports whether t is one of the tiers.
func (t Tier) Valid() bool {
	switch t {
	case TierHuman, TierHigh, TierMedium, TierLow, TierUnknown:
		return true
	default:
		return false
	}
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Record: RecordPolicy{
			Path:          "qa/record.toml",
			MaxTotal:      10,
			MaxPerRule:    3,
			MaxPolicy:     0,
			MaxReviewDays: 180,
			Deciders:      []string{},
			HistoryBase:   "origin/main",
			Trust: Trust{
				Models: map[string]Tier{},
				High:   TierLimits{MaxReviewDays: intPtr(90)},
				Medium: TierLimits{MaxReviewDays: intPtr(30), MaxCount: intPtr(3)},
				Low:    TierLimits{MaxReviewDays: intPtr(14), MaxCount: intPtr(1)},
				Cosign: []Cosign{},
			},
		},
		DocsDir:     "docs/defences",
		ScanExclude: []string{},
		Modules:     []string{},
		Summary:     Summary{FixHeadings: []string{"How to fix correctly"}},
		Tools: Tools{
			Fmt: true, Record: true, Suppression: true, Summary: true, Docs: true, CI: true, AstGrep: true,
			Golangci: true, Analyzers: true, Deadcode: true, Vuln: true, Mod: true, Build: true, Test: true,
			Coverage: true, Mutants: true,
		},
		AstGrep:    AstGrep{Bundled: true},
		GoDeps:     GoDeps{Allowlist: "go-deps.allowlist"},
		BashLimits: BashLimits{Allowlist: "qa/bash-limits.allowlist"},
		Coverage:   Coverage{FailUnderStatements: 80},
		Test:       Test{Cache: true, SlowPackages: SlowReport},
		Mutants:    Mutants{Mode: MutantsOff, Base: "origin/main", ThresholdEfficacy: 100},
	}
}

func intPtr(n int) *int { return &n }

// problems checks what the decoder cannot: a pattern that does not parse, an entry with no
// reason, and a daemon-owned entry that is not one exact file.
func (b BashLimits) problems() []string {
	var problems []string
	for _, e := range b.Exempt {
		if _, err := path.Match(strings.TrimSuffix(e.Pattern, "/"), "x"); err != nil || e.Pattern == "" {
			problems = append(problems, fmt.Sprintf("bash_limits.exempt pattern %q does not parse as a path pattern", e.Pattern))
		}
		if strings.TrimSpace(e.Reason) == "" {
			problems = append(problems, fmt.Sprintf("bash_limits.exempt %q needs a reason", e.Pattern))
		}
	}
	for _, d := range b.DaemonOwned {
		if d.Path == "" || strings.ContainsAny(d.Path, "*?[\\") || strings.HasSuffix(d.Path, "/") || !filepath.IsLocal(d.Path) {
			problems = append(problems, fmt.Sprintf("bash_limits.daemon_owned path %q must be one exact file path inside the root", d.Path))
		}
		if strings.TrimSpace(d.Reason) == "" {
			problems = append(problems, fmt.Sprintf("bash_limits.daemon_owned %q needs a reason", d.Path))
		}
	}
	return problems
}
