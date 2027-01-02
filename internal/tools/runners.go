package tools

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/record"
	"github.com/LongTermSupport/go-qa-ci/internal/root"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// vulnIDPrefix starts every Go vulnerability database identifier; the record exceptions with it
// are the ones the vuln runner owns.
const vulnIDPrefix = "GO-"

// moduleDir is the directory of a module, from the root.
func (e Executor) moduleDir(module string) string {
	return filepath.Join(e.Ctx.Root, filepath.FromSlash(module))
}

// eachModuleInScope runs fn in every module the run's scope reaches. A scope that names only
// files of other modules leaves this one out; the runners themselves always cover a whole module.
func (e Executor) eachModuleInScope(fn func(module, dir string) error) error {
	return e.eachInScope(e.modules(), fn)
}

// eachInScope is eachModuleInScope over the given modules: a scope entry belongs to the deepest of
// them that contains it.
func (e Executor) eachInScope(among []string, fn func(module, dir string) error) error {
	for _, module := range among {
		if _, inScope := e.modulePathsIn(among, module); !inScope {
			continue
		}
		if err := fn(module, e.moduleDir(module)); err != nil {
			return err
		}
	}
	return nil
}

// eachTestModuleInScope is eachModuleInScope over the test and coverage steps' modules, which
// include the nested module holding the analyzer driver; extra says fn is in such a module.
func (e Executor) eachTestModuleInScope(fn func(module, dir string, extra bool) error) error {
	among := e.testModules()
	named := e.modules()
	for _, module := range among {
		if _, inScope := e.modulePathsIn(among, module); !inScope {
			continue
		}
		if err := fn(module, e.moduleDir(module), !slices.Contains(named, module)); err != nil {
			return err
		}
	}
	return nil
}

// unlicensedFindings runs scan in every module and keeps the findings inside the scope that the
// project record does not license, with module-relative paths made root-relative.
func (e Executor) unlicensedFindings(matcher *record.Matcher, scan func(ctx context.Context, dir string, packages ...string) ([]finding.Finding, error)) ([]finding.Finding, error) {
	var reported []finding.Finding
	for _, module := range e.modules() {
		packages, err := e.unignoredPackages(module)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", displayModule(module), err)
		}
		found, err := scan(context.Background(), e.moduleDir(module), packages...)
		if err != nil {
			return nil, fmt.Errorf("in %s: %w", displayModule(module), err)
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
	}
	return reported, nil
}

// loadRecord reads the project record.
func (e Executor) loadRecord() (record.Record, error) {
	rec, err := record.Load(filepath.Join(e.Ctx.Root, filepath.FromSlash(e.Ctx.Config.Record.Path)))
	if err != nil {
		return record.Record{}, fmt.Errorf("%s: %w", e.Ctx.Config.Record.Path, err)
	}
	return rec, nil
}

// runVuln fails every vulnerability whose vulnerable symbol the code calls and the project record
// does not license. On a run over the whole project it also fails the record's vulnerability
// exceptions that licensed nothing, so a fixed advisory leaves no exception behind.
func (e Executor) runVuln() pipeline.Outcome {
	rec, err := e.loadRecord()
	if err != nil {
		return e.fail("%v", err)
	}
	matcher := rec.Matcher()
	reported, err := e.unlicensedFindings(matcher, runners.Vuln)
	if err != nil {
		return e.fail("%v", err)
	}
	if e.wholeProject() {
		var owned []string
		for _, exception := range rec.Exceptions {
			if strings.HasPrefix(strings.TrimSpace(exception.Rule), vulnIDPrefix) {
				owned = append(owned, strings.TrimSpace(exception.Rule))
			}
		}
		reported = append(reported, matcher.StaleFindingsOf(owned, e.Ctx.Config.Record.Path)...)
	}
	return e.reportAll(reported)
}

// runDeadcode fails the functions no main function or test reaches, in the modules that have a
// main package, minus those the project record licenses.
func (e Executor) runDeadcode() pipeline.Outcome {
	rec, err := e.loadRecord()
	if err != nil {
		return e.fail("%v", err)
	}
	matcher := rec.Matcher()
	applied := false
	reported, err := e.unlicensedFindings(matcher, func(ctx context.Context, dir string, packages ...string) ([]finding.Finding, error) {
		found, applies, runErr := runners.Deadcode(ctx, dir, packages...)
		applied = applied || applies
		if runErr != nil {
			return nil, fmt.Errorf("deadcode: %w", runErr)
		}
		return found, nil
	})
	if err != nil {
		return e.fail("%v", err)
	}
	if !applied {
		return pipeline.Skipped("no main package: deadcode starts from main functions, and the unused linter covers libraries")
	}
	if e.wholeProject() {
		reported = append(reported, matcher.StaleFindingsOf([]string{runners.DeadcodeRule}, e.Ctx.Config.Record.Path)...)
	}
	return e.reportAll(reported)
}

// runMod fails a module whose go.mod or go.sum is not tidy, or whose dependencies do not verify.
func (e Executor) runMod() pipeline.Outcome {
	siblings, unheld, err := e.workMembers()
	if err != nil {
		return e.fail("mod: %v", err)
	}
	unlisted, err := e.unlistedModules(unheld)
	if err != nil {
		return e.fail("mod: %v", err)
	}
	for _, f := range unlisted {
		if outcome, bad := e.report("%s", f); bad {
			return outcome
		}
	}
	failed := len(unlisted) > 0
	err = e.eachInScope(append(slices.Clone(e.testModules()), unheld...), func(module, dir string) error {
		problems, err := e.modProblems(module, dir, siblings)
		if err != nil {
			return fmt.Errorf("mod in %s: %w", displayModule(module), err)
		}
		for _, problem := range problems {
			failed = true
			if _, writeErr := fmt.Fprintf(e.Stderr, "error[mod]: %s: %s\n", displayModule(module), problem); writeErr != nil {
				return fmt.Errorf("writing the problem: %w", writeErr)
			}
		}
		return nil
	})
	if err != nil {
		return e.verdict(err, failed)
	}
	workspacesFailed, err := e.workspaceVendorProblems()
	return e.verdict(err, failed || workspacesFailed)
}

// workspaceVendorProblems compares the vendor/ of each go.work that a module of the run builds with
// and whose directory is no module of the run, so no module's check reads it. failed reports that
// one differed.
func (e Executor) workspaceVendorProblems() (failed bool, err error) {
	workspaces := e.workspacesAboveModules()
	if len(workspaces) == 0 {
		return false, nil
	}
	published, err := e.publishedFiles(".")
	if err != nil {
		return false, fmt.Errorf("mod: %w", err)
	}
	for _, workspace := range workspaces {
		problems, err := runners.WorkspaceVendor(context.Background(), e.Ctx.Root, workspace, published)
		if err != nil {
			return failed, fmt.Errorf("mod in %s: %w", workspace, err)
		}
		for _, problem := range problems {
			failed = true
			if _, writeErr := fmt.Fprintf(e.Stderr, "error[mod]: %s: %s\n", workspace, problem); writeErr != nil {
				return failed, fmt.Errorf("writing the problem: %w", writeErr)
			}
		}
	}
	return failed, nil
}

// modProblems checks one module's go.mod: a module a go.work uses has siblings.
func (e Executor) modProblems(module, dir string, siblings map[string][]string) ([]string, error) {
	paths, member := siblings[path.Clean(module)]
	if !member {
		published, err := e.publishedFiles(module)
		if err != nil {
			return nil, err
		}
		return runners.Mod(context.Background(), dir, published...)
	}
	published, err := e.publishedFiles(".")
	if err != nil {
		return nil, err
	}
	return runners.ModUsed(context.Background(), e.Ctx.Root, module, paths, published)
}

// runBuild fails a module whose packages do not compile without their test files. A narrowed run
// builds the changed packages and their importers, like test: a package that stops compiling, or
// that stops providing what an importer's production code needs, is one of those.
func (e Executor) runBuild() pipeline.Outcome {
	failed := false
	err := e.eachModuleInScope(func(module, dir string) error {
		packages, run, packagesErr := e.packagesOf(module)
		if packagesErr != nil {
			return fmt.Errorf("build in %s: %w", displayModule(module), packagesErr)
		}
		if !run {
			return nil
		}
		output, passed, err := runners.Build(context.Background(), dir, packages...)
		if err != nil {
			return fmt.Errorf("build in %s: %w", displayModule(module), err)
		}
		if passed {
			return nil
		}
		failed = true
		if _, writeErr := fmt.Fprintf(e.Stderr, "error[build]: %s: the packages do not compile without their tests\n%s\n", displayModule(module), strings.TrimSpace(output)); writeErr != nil {
			return fmt.Errorf("writing the output: %w", writeErr)
		}
		return nil
	})
	return e.verdict(err, failed)
}

// runTest runs every module's tests as testPlanOf says: with the race detector, and answered from
// Go's test cache where their inputs did not change.
func (e Executor) runTest() pipeline.Outcome {
	if e.Ctx.MergeCoverage != "" {
		return pipeline.Skipped("--merge-coverage: the tests ran in the shards; this run only judges their coverage")
	}
	failed := false
	err := e.eachTestModuleInScope(func(module, dir string, _ bool) error {
		plan, run, planErr := e.testPlanOf(module)
		if planErr != nil {
			return fmt.Errorf("test in %s: %w", displayModule(module), planErr)
		}
		if !run {
			return nil
		}
		var output string
		var passed bool
		var err error
		if e.Ctx.Shard.Sharded() {
			output, passed, err = e.testShard(module, dir, plan)
		} else {
			output, passed, err = e.testModule(module, dir, plan)
		}
		if err != nil {
			return fmt.Errorf("test in %s: %w", displayModule(module), err)
		}
		if passed {
			return nil
		}
		failed = true
		if _, writeErr := fmt.Fprintf(e.Stderr, "error[test]: the test run did not pass in %s\n%s\n", displayModule(module), strings.TrimSpace(output)); writeErr != nil {
			return fmt.Errorf("writing the output: %w", writeErr)
		}
		return nil
	})
	return e.verdict(err, failed)
}

// testShard runs this shard's share of a module's packages, counting statements across the whole
// module, and keeps the profile for the merge. A shard dealt no package keeps an empty profile, so
// the merge still finds every shard.
func (e Executor) testShard(module, dir string, plan runners.TestPlan) (output string, passed bool, err error) {
	shard := e.Ctx.Shard
	profile := filepath.Join(e.Ctx.CoverageOut, runners.ProfileFile(module, shard.Index, shard.Count))
	if err = runners.RemoveProfile(profile); err != nil {
		return "", false, err
	}
	published, err := e.unignoredPackages(module)
	if err != nil {
		return "", false, err
	}
	packages, err := runners.ListPackages(context.Background(), dir, published...)
	if err != nil {
		return "", false, fmt.Errorf("listing the packages: %w", err)
	}
	mine := runners.ShardOf(packages, shard.Index, shard.Count)
	if _, err = fmt.Fprintf(e.Stderr, "go-qa: shard %d of %d: %d of %d packages in %s\n", shard.Index, shard.Count, len(mine), len(packages), displayModule(module)); err != nil {
		return "", false, fmt.Errorf("writing the shard notice: %w", err)
	}
	if len(mine) == 0 {
		return "", true, runners.WriteEmptyProfile(profile)
	}
	plan.Batches = []runners.Batch{{Packages: mine, Race: true}}
	plan.ProfileOut = profile
	output, passed, _, err = runners.TestAndMeasure(context.Background(), dir, published, plan)
	if err != nil {
		return "", false, fmt.Errorf("running the tests and measuring coverage: %w", err)
	}
	return output, passed, nil
}

// testModule runs the tests of a module. When the run shares its test run with the coverage step,
// the same go test run also measures the coverage and keeps it for that step.
func (e Executor) testModule(module, dir string, plan runners.TestPlan) (output string, passed bool, err error) {
	if e.Shared == nil {
		output, passed, err = runners.Test(context.Background(), dir, plan)
		if err != nil {
			return "", false, fmt.Errorf("running the tests: %w", err)
		}
		return output, passed, nil
	}
	measured, measure, err := e.measuredOf(module)
	if err != nil {
		return "", false, err
	}
	output, passed, cov, err := runners.TestAndMeasure(context.Background(), dir, measured, plan)
	if err != nil {
		return "", false, fmt.Errorf("running the tests and measuring coverage: %w", err)
	}
	if passed && measure {
		e.Shared.put(module, cov)
	}
	return output, passed, nil
}

// runCoverage fails a module whose statement coverage is below the configured threshold.
func (e Executor) runCoverage() pipeline.Outcome {
	if e.Ctx.Shard.Sharded() {
		return pipeline.Skipped("--shard: coverage is judged once, over the profiles of every shard, by --merge-coverage")
	}
	threshold := e.Ctx.Config.Coverage.FailUnderStatements
	failed := false
	err := e.eachTestModuleInScope(func(module, dir string, extra bool) error {
		plan, run, planErr := e.testPlanOf(module)
		if planErr != nil {
			return fmt.Errorf("coverage in %s: %w", displayModule(module), planErr)
		}
		measured, measure, measureErr := e.measuredOf(module)
		if measureErr != nil {
			return fmt.Errorf("coverage in %s: %w", displayModule(module), measureErr)
		}
		if !run || !measure {
			return nil
		}
		problems, err := e.coverageProblems(module, dir, threshold, measured, plan)
		if err != nil {
			return fmt.Errorf("coverage in %s: %w", displayModule(module), err)
		}
		for _, message := range problems {
			if extra {
				// The nested analyzers module's coverage is reported, not judged: its tests run in the
				// test step, and a project's rule tests are not held to the threshold of its product.
				if _, writeErr := fmt.Fprintf(e.Stderr, "note[coverage]: %s: %s (not judged: outside the threshold)\n", displayModule(module), message); writeErr != nil {
					return fmt.Errorf("writing the note: %w", writeErr)
				}
				continue
			}
			failed = true
			if _, writeErr := fmt.Fprintf(e.Stderr, "error[coverage]: %s: %s\n", displayModule(module), message); writeErr != nil {
				return fmt.Errorf("writing the problem: %w", writeErr)
			}
		}
		return nil
	})
	return e.verdict(err, failed)
}

// coverageProblems is every way the module misses the threshold: over the whole suite and, when
// coverage.per_package is on, package by package. Over merged shard profiles the tests ran in the
// shards, so the per-package run is not made and a note says so.
func (e Executor) coverageProblems(module, dir string, threshold int, measured []string, plan runners.TestPlan) ([]string, error) {
	suite, err := e.coverageProblem(module, dir, threshold, measured, plan)
	if err != nil {
		return nil, err
	}
	var problems []string
	if suite.message != "" {
		problems = append(problems, suite.message)
	}
	if !e.Ctx.Config.Coverage.PerPackage {
		return problems, nil
	}
	if e.Ctx.MergeCoverage != "" {
		if _, writeErr := fmt.Fprintf(e.Stderr, "note[coverage]: %s: coverage.per_package is not judged over merged shard profiles: the tests ran in the shards\n", displayModule(module)); writeErr != nil {
			return nil, fmt.Errorf("writing the note: %w", writeErr)
		}
		return problems, nil
	}
	if !suite.measured {
		return problems, nil
	}
	more, err := e.packagesUnderTheFloor(module, dir, threshold, measured, plan, suite.total)
	if err != nil {
		return nil, err
	}
	return append(problems, more...), nil
}

// suiteCoverage is how a module stands against the threshold over the whole suite.
type suiteCoverage struct {
	// message describes how the module misses the threshold; it is empty when the threshold is met.
	message string
	// total is the whole-suite percentage of statements covered.
	total float64
	// measured is whether the tests ran here and passed, so a per-package run can follow: false for
	// failing tests, and for profiles merged from shards, whose tests ran elsewhere.
	measured bool
}

// coverageProblem judges the module against the threshold over the whole suite. The coverage is the
// test step's, from the shared run, when there is one; otherwise it is measured here in a run of
// its own. Failing tests are a problem of the coverage gate too: nothing was measured.
func (e Executor) coverageProblem(module, dir string, threshold int, measured []string, plan runners.TestPlan) (suiteCoverage, error) {
	cov, shared := e.Shared.take(module)
	merged := e.Ctx.MergeCoverage != ""
	if merged {
		var found bool
		var err error
		cov, found, err = runners.MergedCoverage(context.Background(), dir, e.Ctx.MergeCoverage, module)
		if err != nil {
			return suiteCoverage{}, fmt.Errorf("merging the shard profiles: %w", err)
		}
		if !found {
			return suiteCoverage{}, fmt.Errorf("%s holds no shard profile of %s", e.Ctx.MergeCoverage, displayModule(module))
		}
		shared = true
	}
	if !shared {
		var err error
		cov, err = runners.MeasureCoverage(context.Background(), dir, measured, plan)
		var testsFailed *runners.TestsFailedError
		if errors.As(err, &testsFailed) {
			return suiteCoverage{message: strings.TrimSpace(testsFailed.Error())}, nil
		}
		if err != nil {
			return suiteCoverage{}, fmt.Errorf("measuring: %w", err)
		}
	}
	judged := suiteCoverage{total: cov.Total, measured: !merged}
	// A scope with no coverable statement has nothing to fall short: go reports its total as 0.0%,
	// which measures nothing. Its tests have still run, and a failing one was reported above.
	if cov.Statements == 0 || cov.Total >= float64(threshold) {
		return judged, nil
	}
	judged.message = fmt.Sprintf("statement coverage %.1f%% is below fail_under_statements = %d", cov.Total, threshold)
	if len(cov.Uncovered) > 0 {
		judged.message += "\n  functions no test reaches:\n    " + strings.Join(cov.Uncovered, "\n    ")
	}
	return judged, nil
}

// packagesUnderTheFloor names every measured package whose own tests cover less than the threshold
// of its own statements, each with the whole-suite figure beside it, which a test of one package
// reaching the code of another lifts. A package with no statement has no figure and is not judged;
// a package with statements and no test is at 0.0 and is. Failing tests are reported as such.
func (e Executor) packagesUnderTheFloor(module, dir string, threshold int, measured []string, plan runners.TestPlan, suiteTotal float64) ([]string, error) {
	figures, err := runners.MeasurePackages(context.Background(), dir, measured, plan)
	var testsFailed *runners.TestsFailedError
	if errors.As(err, &testsFailed) {
		return []string{strings.TrimSpace(testsFailed.Error())}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("measuring each package on its own in %s: %w", displayModule(module), err)
	}
	var problems []string
	for _, pkg := range slices.Sorted(maps.Keys(figures)) {
		if figures[pkg] < float64(threshold) {
			problems = append(problems, fmt.Sprintf("%s: statement coverage %.1f%% on its own is below fail_under_statements = %d (whole suite: %.1f%%)", pkg, figures[pkg], threshold, suiteTotal))
		}
	}
	return problems, nil
}

// runMutants runs mutation testing in the configured mode and fails when the tests kill too few
// mutants. Mode off skips the step, saying so.
func (e Executor) runMutants() pipeline.Outcome {
	mutants := e.Ctx.Config.Mutants
	if mutants.Mode == config.MutantsOff {
		return pipeline.Skipped("mutants.mode is off")
	}
	opts := runners.MutantsOptions{Mode: mutants.Mode, Base: mutants.Base, ThresholdEfficacy: mutants.ThresholdEfficacy, Workers: mutants.Workers}
	failed := false
	err := e.eachModuleInScope(func(module, dir string) error {
		output, passed, err := runners.Mutants(context.Background(), dir, opts)
		if err != nil {
			return fmt.Errorf("mutants in %s: %w", displayModule(module), err)
		}
		if passed {
			return nil
		}
		failed = true
		if _, writeErr := fmt.Fprintf(e.Stderr, "error[mutants]: too few mutants were killed in %s (threshold_efficacy = %d)\n%s\n", displayModule(module), mutants.ThresholdEfficacy, strings.TrimSpace(output)); writeErr != nil {
			return fmt.Errorf("writing the output: %w", writeErr)
		}
		return nil
	})
	return e.verdict(err, failed)
}

// verdict turns the result of a per-module loop into an outcome: an error is reported and fails.
func (e Executor) verdict(err error, failed bool) pipeline.Outcome {
	if err != nil {
		return e.fail("%v", err)
	}
	if failed {
		return pipeline.Failed()
	}
	return pipeline.Passed()
}
