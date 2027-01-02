package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/LongTermSupport/go-qa-ci/internal/astgrep"
	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/date"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/root"
	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// DBFPointer is printed after a failing run: failures name a rule, the method explains why.
const DBFPointer = "Defence Before Fix: a failure that names an identifier belongs to a class of defect; fix the class, not only the instance.\n" +
	"Method: https://defence-before-fix.github.io/"

// docsOnlyPicks is the refusal of --docs-only beside a flag that also chooses the tools.
const docsOnlyPicks = "go-qa run: --docs-only picks the tools itself; " +
	"it cannot be combined with %s"

// listFlag is a repeatable string flag.
type listFlag []string

func (l *listFlag) String() string { return strings.Join(*l, ",") }

func (l *listFlag) Set(v string) error {
	*l = append(*l, v)
	return nil
}

// runOptions are the parsed flags of the run subcommand.
type runOptions struct {
	base     string
	tools    listFlag
	paths    listFlag
	ci       bool
	noFix    bool
	failFast bool
	changed  bool
	docsOnly bool
	noCache  bool
	also     listFlag
	shard    string
	// coverageOut and mergeCoverage are the profile directories of a sharded run.
	coverageOut   string
	mergeCoverage string
}

// parseShard reads --shard "I/N" (I from 1 to N); empty means no sharding.
func parseShard(value string) (tools.Shard, error) {
	if value == "" {
		return tools.Shard{}, nil
	}
	index, count, found := strings.Cut(value, "/")
	i, errI := strconv.Atoi(index)
	n, errN := strconv.Atoi(count)
	if !found || strings.HasPrefix(index, "+") || strings.HasPrefix(count, "+") || errI != nil || errN != nil || i < 1 || n < 1 || i > n {
		return tools.Shard{}, fmt.Errorf("--shard %q: want INDEX/COUNT with 1 <= INDEX <= COUNT, such as 2/4", value)
	}
	return tools.Shard{Index: i, Count: n}, nil
}

// alsoPackages is the package directories --also-packages named: each value is comma-separated,
// and an empty entry is refused rather than read as the root package.
func (o runOptions) alsoPackages() ([]string, error) {
	var dirs []string
	for _, value := range o.also {
		for dir := range strings.SplitSeq(value, ",") {
			if dir == "" {
				return nil, fmt.Errorf("--also-packages %q holds an empty entry", value)
			}
			dirs = append(dirs, dir)
		}
	}
	return dirs, nil
}

// parseRun parses the run flags; when ok is false the caller returns code.
func parseRun(args []string, stderr io.Writer) (opts runOptions, code int, ok bool) {
	flags := flag.NewFlagSet("go-qa run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Var(&opts.tools, "t", "run only this tool (repeatable); default: every enabled tool")
	flags.Var(&opts.paths, "p", "limit the run to this file or directory (repeatable)")
	flags.BoolVar(&opts.ci, "ci", false, "CI mode: autofix, then fail if the tree changed, and rerun every test uncached and shuffled (implied by CI)")
	flags.BoolVar(&opts.noFix, "no-fix", false, "check formatting without modifying files")
	flags.BoolVar(&opts.failFast, "fail-fast", false, "stop at the first failure")
	flags.BoolVar(&opts.noCache, "no-cache", false, "rerun every test, uncached and shuffled, for this run (test.cache = false; --ci implies it); "+
		"by default a local run lets Go's test cache answer a test whose inputs did not change")
	flags.BoolVar(&opts.changed, "changed", false, "diff mode, for fast local iteration (the full run stays the gate before a push): "+
		"per-package engines run on the changed packages and their importers, file-scoped detectors on the changed files, "+
		"the repo-wide defences always; changed = files changed against HEAD plus untracked files that are not ignored; "+
		"a change to go.mod, go.sum, the golangci configuration, the tool lock or a configured rule source widens the run to everything")
	flags.BoolVar(&opts.docsOnly, "docs-only", false,
		"for a change that touched only documentation: run the built-in documentation defences "+
			"and every project stage marked docs_only, each whole; it picks the tools itself, "+
			"so it cannot be combined with -t or --changed")
	flags.StringVar(&opts.base, "base", "", "with --changed: compare with the merge base of this ref and HEAD (plus the working tree) instead of HEAD")
	flags.Var(&opts.also, "also-packages", "with --changed: run these packages and their importers as if they had changed "+
		"(comma-separated, repeatable; root-relative package directories, a trailing /... for every package below), "+
		"for a change the diff cannot see, such as a file outside the root that their tests read; one that names no package is an error")
	flags.StringVar(&opts.shard, "shard", "", "run only shard INDEX/COUNT (such as 2/4) of each module's packages, for a CI that splits the test step across jobs; "+
		"needs --coverage-out, and the coverage step does not judge a shard: run --merge-coverage afterwards")
	flags.StringVar(&opts.coverageOut, "coverage-out", "", "with --shard: the directory this shard leaves its coverage profile in")
	flags.StringVar(&opts.mergeCoverage, "merge-coverage", "", "judge the coverage of the profiles every shard left in this directory "+
		"(one directory, all shards of every module); the test step does not run, so select the coverage step: -t coverage")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, ExitOK, false
		}
		// flag has already described the failure on stderr.
		return opts, ExitUsage, false
	}
	if flags.NArg() > 0 {
		return opts, emit(stderr, ExitUsage, "go-qa run: unexpected argument %q", flags.Arg(0)), false
	}
	switch {
	case opts.docsOnly && len(opts.tools) > 0:
		return opts, emit(stderr, ExitUsage, docsOnlyPicks, "-t"), false
	case opts.docsOnly && opts.changed:
		return opts, emit(stderr, ExitUsage, docsOnlyPicks, "--changed"), false
	case opts.base != "" && !opts.changed:
		return opts, emit(stderr, ExitUsage, "go-qa run: --base needs --changed"), false
	case len(opts.also) > 0 && !opts.changed:
		return opts, emit(stderr, ExitUsage, "go-qa run: --also-packages needs --changed"), false
	case opts.coverageOut != "" && opts.shard == "":
		return opts, emit(stderr, ExitUsage, "go-qa run: --coverage-out needs --shard"), false
	case opts.shard != "" && opts.coverageOut == "":
		return opts, emit(stderr, ExitUsage, "go-qa run: --shard needs --coverage-out: a shard's coverage is judged after the merge, from its profile"), false
	case opts.mergeCoverage != "" && (opts.shard != "" || opts.changed || len(opts.paths) > 0):
		return opts, emit(stderr, ExitUsage, "go-qa run: --merge-coverage judges every shard's profile of the whole project; it cannot be combined with --shard, --changed or -p"), false
	case opts.shard != "" && (opts.changed || len(opts.paths) > 0):
		return opts, emit(stderr, ExitUsage, "go-qa run: --shard splits the whole project's packages; it cannot be combined with --changed or -p"), false
	case opts.mergeCoverage != "" && !slices.Contains(opts.tools, "coverage"):
		return opts, emit(stderr, ExitUsage, "go-qa run: --merge-coverage judges nothing unless the coverage step is selected: add -t coverage"), false
	case opts.shard != "" && !slices.Contains(opts.tools, "test"):
		return opts, emit(stderr, ExitUsage, "go-qa run: --shard splits the test step; select it with -t test"), false
	case opts.changed && len(opts.paths) > 0:
		return opts, emit(stderr, ExitUsage, "go-qa run: --changed chooses the scope itself; it cannot be combined with -p"), false
	}
	return opts, ExitOK, true
}

// ciEnabled reports whether the CI environment variable asks for CI mode: set, and neither
// "false" nor "0".
func ciEnabled() bool {
	v := os.Getenv("CI")
	return v != "" && v != "false" && v != "0"
}

func runPipeline(rootPath, configFile string, cfg config.Config, opts runOptions, newExecutor ExecutorFactory, newToolchain ToolchainFactory, stdout, stderr io.Writer) int {
	ci := opts.ci || ciEnabled()
	// A CI run is the gate a protected branch moves on: it reruns every test, shuffled, whatever
	// the cache holds. Local runs stay cached unless --no-cache asks otherwise.
	if opts.noCache || ci {
		cfg.Test.Cache = false
	}
	names := []string(opts.tools)
	if opts.docsOnly {
		names = tools.DocsOnlyNames(cfg)
	}
	steps, err := tools.Select(names, cfg)
	if err != nil {
		return emit(stderr, ExitUsage, "go-qa: %v", err)
	}
	if err = refuseUnreadLinks(context.Background(), rootPath, cfg); err != nil {
		return emit(stderr, ExitFailure, "go-qa: %v", err)
	}
	if err = ensureTools(context.Background(), newToolchain, tools.Needs(steps, cfg), stderr); err != nil {
		return emit(stderr, ExitFailure, "go-qa: %v", err)
	}
	scope := make([]string, 0, len(opts.paths))
	for _, path := range opts.paths {
		rel, err := root.Relative(rootPath, path)
		if err != nil {
			return emit(stderr, ExitUsage, "go-qa: %v", err)
		}
		scope = append(scope, rel)
	}
	shard, err := parseShard(opts.shard)
	if err != nil {
		return emit(stderr, ExitUsage, "go-qa: %v", err)
	}
	dirs, err := absDirs(opts.coverageOut, opts.mergeCoverage)
	if err != nil {
		return emit(stderr, ExitUsage, "go-qa: %v", err)
	}
	coverageOut, mergeCoverage := dirs[0], dirs[1]
	var diff *changed.Plan
	if opts.changed {
		configRel, err := config.RootRelative(rootPath, configFile)
		if err != nil {
			return emit(stderr, ExitUsage, "go-qa: %v", err)
		}
		ruleSources, err := widenSources(context.Background(), rootPath, cfg)
		if err != nil {
			return emit(stderr, ExitUsage, "go-qa: --changed: %v", err)
		}
		also, err := opts.alsoPackages()
		if err != nil {
			return emit(stderr, ExitUsage, "go-qa: %v", err)
		}
		diff, err = changed.Compute(context.Background(), changed.Options{
			Root:      rootPath,
			Base:      opts.base,
			Modules:   cfg.TestModules(),
			Widen:     append([]string{cfg.Record.Path, configRel}, ruleSources.files...),
			WidenDirs: ruleSources.dirs,
			Also:      also,
			Reads:     cfg.Test.ChangedReads(),
		})
		if err != nil {
			return emit(stderr, ExitUsage, "go-qa: --changed: %v", err)
		}
	}
	configPath, err := config.RootRelative(rootPath, configFile)
	if err != nil {
		return emit(stderr, ExitUsage, "go-qa: %v", err)
	}
	ctx := tools.Context{
		Root:       rootPath,
		Config:     cfg,
		ConfigFile: configPath,
		Scope:      scope,
		CI:         ci,
		Fix:        !opts.noFix,
		Today:      date.Today(),
		Diff:       diff,

		Shard:         shard,
		CoverageOut:   coverageOut,
		MergeCoverage: mergeCoverage,
	}
	for _, step := range steps {
		ctx.Selected = append(ctx.Selected, step.Name)
	}
	timed := pipeline.NewTimed(newExecutor(ctx, stderr), stderr, time.Now)
	report := pipeline.Execute(steps, timed, opts.failFast)
	if _, err := io.WriteString(stderr, timed.Summary()); err != nil || timed.Err() != nil {
		return emit(stderr, ExitFailure, "go-qa: writing stage times: %v", errors.Join(err, timed.Err()))
	}
	if _, err := io.WriteString(stdout, renderRunSummary(report, scope, diff, handKeptNotes(rootPath, configPath, cfg, diff))); err != nil {
		return emit(stderr, ExitFailure, "go-qa: %v", err)
	}
	if !report.Passed {
		return ExitFailure
	}
	return ExitOK
}

// absDirs makes the shard profile directories absolute, so each module's run, which starts in the
// module's directory, finds the same one.
func absDirs(dirs ...string) ([]string, error) {
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir != "" {
			abs, err := filepath.Abs(dir)
			if err != nil {
				return nil, fmt.Errorf("resolving %s: %w", dir, err)
			}
			dir = abs
		}
		out = append(out, dir)
	}
	return out, nil
}

// handKeptNotes names, for a --changed run, the packages that rest on a declaration kept by
// hand: the run that selects no package is the one an incomplete list hurts. Without a
// declaration there is none to name.
func handKeptNotes(rootPath, configPath string, cfg config.Config, diff *changed.Plan) string {
	if diff == nil || len(cfg.Test.Reads) == 0 {
		return ""
	}
	reads, err := testreads.Check(context.Background(), testreads.Options{
		Root: rootPath, Modules: cfg.TestModules(), Reads: cfg.Test.ChangedReads(), ConfigFile: configPath,
	})
	if err != nil {
		return fmt.Sprintf("note[testreads]: could not tell which packages rest on a hand-kept declaration: %v\n", err)
	}
	var out strings.Builder
	for _, kept := range reads.HandKept {
		out.WriteString(kept.Note())
	}
	return out.String()
}

// renderRunSummary renders the run summary table, the stop notice and, on failure, the DBF pointer.
func renderRunSummary(report pipeline.Report, scope []string, diff *changed.Plan, notes string) string {
	var out strings.Builder
	out.WriteString("\ngo-qa summary:\n")
	if diff != nil {
		out.WriteString(diff.Describe())
		out.WriteString(notes)
	}
	if len(scope) > 0 {
		fmt.Fprintf(&out, "scope: %s\n", strings.Join(scope, ", "))
	}
	for _, result := range report.Results {
		text := "passed"
		switch result.Outcome.Kind {
		case pipeline.KindFailed:
			text = "FAILED"
			if result.Outcome.Reason != "" {
				text += " (" + result.Outcome.Reason + ")"
			}
		case pipeline.KindSkipped:
			text = "skipped (" + result.Outcome.Reason + ")"
		case pipeline.KindPassed:
		}
		fmt.Fprintf(&out, "  %-10s %-12s %s\n", result.Step.Phase, result.Step.Name, text)
	}
	if report.StoppedBeforeRunners {
		out.WriteString("format or detector failed: runners were not started\n")
	}
	if !report.Passed {
		out.WriteString("\n" + DBFPointer + "\n")
	}
	return out.String()
}

// ruleSources are the project paths whose change can alter a detector's verdict on files it did
// not touch: a tightened rule must be re-applied to the whole project.
type ruleSources struct {
	files []string
	dirs  []string
}

// widenSources reads, from the configuration, where the project keeps its rules: the ast-grep
// configuration and its rule and test directories, the documentation directory, and the files the
// analyzer driver is built from. Nothing is assumed by directory name.
func widenSources(ctx context.Context, rootPath string, cfg config.Config) (ruleSources, error) {
	sources := ruleSources{dirs: []string{cfg.DocsDir}}
	project, found, err := astgrep.LoadProject(rootPath)
	if err != nil {
		return ruleSources{}, fmt.Errorf("reading the ast-grep rule sources: %w", err)
	}
	if found {
		sources.files = append(sources.files, astgrep.ConfigFile)
		sources.dirs = append(sources.dirs, project.RuleDirs...)
		sources.dirs = append(sources.dirs, project.TestDirs...)
	}
	if cfg.Analyzers.Driver == "" {
		if cfg.Analyzers.Module != "" {
			sources.dirs = append(sources.dirs, cfg.Analyzers.Module)
		}
		return sources, nil
	}
	// Only what the driver binary is built from is a rule source: a test file or fixture of the rule
	// packages is not compiled into it, so a change there cannot change a verdict. When the build
	// closure cannot be listed the whole directory widens, which is always safe.
	files, err := driverClosure(ctx, rootPath, cfg.Analyzers)
	if err != nil {
		fallback := strings.TrimSuffix(strings.TrimPrefix(cfg.Analyzers.Driver, "./"), "/...")
		if cfg.Analyzers.Module != "" {
			fallback = cfg.Analyzers.Module
		}
		sources.dirs = append(sources.dirs, fallback)
		return sources, nil
	}
	sources.files = append(sources.files, files...)
	return sources, nil
}
