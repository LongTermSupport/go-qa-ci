package tools

import (
	"context"
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/golangci"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/record"
	"github.com/LongTermSupport/go-qa-ci/internal/root"
	"github.com/LongTermSupport/go-qa-ci/internal/worktree"
)

// modules lists the directories of the Go modules a run covers, relative to the root and
// slash-separated: the root module ("") and the further modules the configuration names.
func (e Executor) modules() []string {
	return append([]string{""}, e.Ctx.Config.Modules...)
}

// modulePaths returns the scope entries that belong to module, relative to its directory, and
// whether the module is in scope at all. A nil slice with true means the whole module.
func (e Executor) modulePaths(module string) (paths []string, inScope bool) {
	return e.modulePathsIn(e.modules(), module)
}

// testModules is modules() plus the nested module holding the analyzer driver, which only the
// test and coverage steps cover (see config.Config.TestModules).
func (e Executor) testModules() []string {
	return e.Ctx.Config.TestModules()
}

// modulePathsIn is modulePaths among the given modules: a scope entry belongs to the deepest of
// them that contains it.
func (e Executor) modulePathsIn(among []string, module string) (paths []string, inScope bool) {
	if len(e.Ctx.Scope) == 0 {
		return nil, true
	}
	for _, entry := range e.Ctx.Scope {
		if entry == "." {
			return nil, true
		}
		if owner := ownerAmong(among, entry); owner == module {
			rel := strings.TrimPrefix(strings.TrimPrefix(entry, module), "/")
			if rel == "" {
				return nil, true
			}
			paths = append(paths, rel)
		}
	}
	return paths, len(paths) > 0
}

// ownerAmong is the deepest of the given modules whose directory contains entry.
func ownerAmong(among []string, entry string) string {
	best := ""
	for _, module := range among {
		if module == "" || entry == module || strings.HasPrefix(entry, module+"/") {
			if len(module) >= len(best) {
				best = module
			}
		}
	}
	return best
}

// displayModule names a module directory for messages; the root module is ".".
func displayModule(module string) string {
	if module == "" {
		return "."
	}
	return module
}

// forEachModule runs fn in every module directory with the configuration that applies there.
func (e Executor) forEachModule(fn func(module, dir, configPath string) error) error {
	for _, module := range e.modules() {
		dir := filepath.Join(e.Ctx.Root, filepath.FromSlash(module))
		if err := golangci.RefuseLink(context.Background(), e.Ctx.Root, dir); err != nil {
			return fmt.Errorf("configuration for %s: %w", displayModule(module), err)
		}
		configPath, cleanup, err := golangci.Config(dir)
		if err != nil {
			return fmt.Errorf("configuration for %s: %w", displayModule(module), err)
		}
		err = fn(module, dir, configPath)
		cleanup()
		if err != nil {
			return err
		}
	}
	return nil
}

// runFmt applies the formatters. Outside CI it rewrites the files (or, with fixing off, fails with
// the diff); in CI it rewrites them and then fails because the working tree changed.
func (e Executor) runFmt() pipeline.Outcome {
	runner, err := golangci.Locate()
	if err != nil {
		return e.fail("%v", err)
	}
	check := !e.Ctx.Fix && !e.Ctx.CI
	var before map[string]string
	// A run that rewrites files, in CI or locally, takes the working tree first so it can say what it
	// changed: CI fails on it, a local run passes and says so (issue 101).
	tracked := e.Ctx.CI || !check
	if tracked {
		if before, err = worktree.Snapshot(e.Ctx.Root); err != nil {
			return e.fail("%v", err)
		}
	}
	failed := false
	var ciDiffs []string
	err = e.forEachModule(func(module, dir, configPath string) error {
		paths, inScope, scopeErr := e.fmtScope(module)
		if scopeErr != nil || !inScope {
			return scopeErr
		}
		if e.Ctx.CI {
			// The rewrite below leaves nothing to show, and a CI log is the only place a seat
			// without the formatters can learn what they want (issue 612): take the diff first.
			pending, diffErr := runner.Format(context.Background(), dir, configPath, paths, true)
			if diffErr != nil {
				return fmt.Errorf("fmt in %s: %w", displayModule(module), diffErr)
			}
			if pending != "" {
				ciDiffs = append(ciDiffs, pending)
			}
		}
		diff, formatErr := runner.Format(context.Background(), dir, configPath, paths, check)
		if formatErr != nil {
			return fmt.Errorf("fmt in %s: %w", displayModule(module), formatErr)
		}
		if diff != "" {
			failed = true
			if _, writeErr := fmt.Fprintf(e.Stderr, "error[fmt]: formatting would change these files; run go-qa without --no-fix\n%s\n", diff); writeErr != nil {
				return fmt.Errorf("writing the diff: %w", writeErr)
			}
		}
		return nil
	})
	if err != nil {
		return e.fail("%v", err)
	}
	if tracked {
		if outcome, stop := e.judgeRewrite(before, ciDiffs); stop {
			return outcome
		}
	}
	if failed {
		return pipeline.Failed()
	}
	return pipeline.Passed()
}

// judgeRewrite compares the working tree with the snapshot taken before the formatters ran. Files
// they changed fail a CI run, with the diff taken beforehand; a local run says which files it
// rewrote and goes on (issue 101). It reports an outcome and true only where the stage must stop.
func (e Executor) judgeRewrite(before map[string]string, ciDiffs []string) (pipeline.Outcome, bool) {
	after, err := worktree.Snapshot(e.Ctx.Root)
	if err != nil {
		return e.fail("%v", err), true
	}
	changed := worktree.Changed(before, after)
	if len(changed) == 0 {
		return pipeline.Outcome{}, false
	}
	if e.Ctx.CI {
		return e.fail("error[fmt]: working tree changed: formatting rewrote %s; commit the formatted code, which is this diff:\n%s",
			strings.Join(changed, ", "), strings.Join(ciDiffs, "\n")), true
	}
	if _, err := fmt.Fprintf(e.Stderr, "note[fmt]: formatting rewrote %d file(s), still passing; they are changed in your working tree, so stage them before you commit: %s\n",
		len(changed), strings.Join(changed, ", ")); err != nil {
		return e.fail("writing the note: %v", err), true
	}
	return pipeline.Outcome{}, false
}

// runGolangci runs the aggregated linters, keeps the findings inside the scope that the project
// record does not license, and prints the rest compiler-style.
func (e Executor) runGolangci() pipeline.Outcome {
	runner, err := golangci.Locate()
	if err != nil {
		return e.fail("%v", err)
	}
	rec, err := record.Load(filepath.Join(e.Ctx.Root, filepath.FromSlash(e.Ctx.Config.Record.Path)))
	if err != nil {
		return e.fail("%s: %v", e.Ctx.Config.Record.Path, err)
	}
	matcher := rec.Matcher()
	var reported []finding.Finding
	err = e.forEachModule(func(module, dir, configPath string) error {
		packages, run, packagesErr := e.packagesOf(module)
		if packagesErr != nil {
			return fmt.Errorf("lint in %s: %w", displayModule(module), packagesErr)
		}
		if !run {
			return nil
		}
		found, lintErr := runner.Lint(context.Background(), dir, configPath, packages...)
		if lintErr != nil {
			return fmt.Errorf("lint in %s: %w", displayModule(module), lintErr)
		}
		for _, f := range found {
			f.Path = path.Join(module, f.Path)
			if !root.InScope(f.Path, e.Ctx.Scope) {
				continue
			}
			if _, licensed := matcher.Finding(f.Rule, f.Path); licensed {
				continue
			}
			reported = append(reported, f)
		}
		return nil
	})
	if err != nil {
		return e.fail("%v", err)
	}
	for _, f := range reported {
		if outcome, bad := e.report("%s", f); bad {
			return outcome
		}
	}
	if len(reported) > 0 {
		return pipeline.Failed()
	}
	return pipeline.Passed()
}
