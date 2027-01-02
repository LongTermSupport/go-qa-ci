// Package tools is the catalogue of go-qa tools in execution order.
package tools

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/date"
	"github.com/LongTermSupport/go-qa-ci/internal/defences"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/stage"
)

// Tool is one catalogue entry.
type Tool struct {
	// Enabled reports whether the configuration switches the tool on.
	Enabled func(config.Tools) bool
	// Name is the name used with `-t` and in the configuration.
	Name string
	// Phase is the phase the tool runs in.
	Phase pipeline.Phase
}

// Catalogue returns every tool in execution order.
func Catalogue() []Tool {
	return []Tool{
		{Name: "fmt", Phase: pipeline.PhaseFormat, Enabled: func(t config.Tools) bool { return t.Fmt }},
		{Name: "record", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Record }},
		{Name: "suppression", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Suppression }},
		{Name: "summary", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Summary }},
		{Name: "docs", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Docs }},
		{Name: "ci", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.CI }},
		{Name: "ast-grep", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.AstGrep }},
		{Name: "golangci", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Golangci }},
		{Name: "analyzers", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Analyzers }},
		{Name: "deadcode", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.Deadcode }},
		{Name: "go-deps", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.GoDeps }},
		{Name: "bash-limits", Phase: pipeline.PhaseDetectors, Enabled: func(t config.Tools) bool { return t.BashLimits }},
		{Name: "vuln", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Vuln }},
		{Name: "mod", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Mod }},
		{Name: "build", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Build }},
		{Name: "test", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Test }},
		{Name: "coverage", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Coverage }},
		{Name: "mutants", Phase: pipeline.PhaseRunners, Enabled: func(t config.Tools) bool { return t.Mutants }},
	}
}

// FromName returns the tool a `-t` name selects.
func FromName(name string) (Tool, bool) {
	for _, tool := range Catalogue() {
		if tool.Name == name {
			return tool, true
		}
	}
	return Tool{}, false
}

// Select returns the steps a run executes: the enabled tools and every project stage when names is
// empty, otherwise the tools and stages named (enabled or not), deduplicated, plus the record
// check when a tool that applies the record is named. An unknown name is an error listing the known
// ones.
func Select(names []string, cfg config.Config) ([]pipeline.Step, error) {
	catalogue := Catalogue()
	var steps []pipeline.Step
	if len(names) == 0 {
		for rank, tool := range catalogue {
			if tool.Enabled(cfg.Tools) {
				steps = append(steps, tool.Step(rank))
			}
		}
		for i := range cfg.Stages {
			step, err := stageStep(cfg, i)
			if err != nil {
				return nil, err
			}
			steps = append(steps, step)
		}
		return steps, nil
	}
	for _, name := range names {
		if rank := indexOf(catalogue, name); rank >= 0 {
			steps = append(steps, catalogue[rank].Step(rank))
			continue
		}
		i := slices.IndexFunc(cfg.Stages, func(s stage.Stage) bool { return s.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("unknown tool %q; known tools and stages: %s", name, strings.Join(slices.Concat(Names(), StageNames(cfg)), ", "))
		}
		step, err := stageStep(cfg, i)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	return withRecordCheck(steps, catalogue, cfg), nil
}

// DocsOnly is the built-in defences a run for a change that touched only documentation executes:
// the ones that judge the repository as a whole and read documentation. Nothing else names them.
func DocsOnly() []string {
	return []string{"record", "suppression", "summary", "docs", "ci"}
}

// DocsOnlyNames is what `go-qa run --docs-only` selects: the built-in documentation defences and
// then every project stage marked docs_only, in declared order.
func DocsOnlyNames(cfg config.Config) []string {
	names := DocsOnly()
	for _, s := range cfg.Stages {
		if s.DocsOnly {
			names = append(names, s.Name)
		}
	}
	return names
}

// withRecordCheck adds the record tool to a named selection that applies the record, when the
// configuration switches it on: every tool but fmt reads the record, and an invalid entry must fail
// the run before it can license anything, whichever tools `-t` names.
func withRecordCheck(steps []pipeline.Step, catalogue []Tool, cfg config.Config) []pipeline.Step {
	rank := indexOf(catalogue, "record")
	if !cfg.Tools.Record || slices.ContainsFunc(steps, func(s pipeline.Step) bool { return s.Name == "record" }) {
		return steps
	}
	if !slices.ContainsFunc(steps, func(s pipeline.Step) bool { return s.Name != "fmt" }) {
		return steps
	}
	return append(steps, catalogue[rank].Step(rank))
}

// stageStep is the step of the project stage declared at position i; its rank follows every
// built-in tool of its phase, in declared order.
func stageStep(cfg config.Config, i int) (pipeline.Step, error) {
	s := cfg.Stages[i]
	phase, err := s.PhaseOf()
	if err != nil {
		return pipeline.Step{}, fmt.Errorf("selecting a stage: %w", err)
	}
	return pipeline.Step{Name: s.Name, Phase: phase, Rank: pipeline.StageRank + i}, nil
}

// StageNames lists the names of the project stages in declared order.
func StageNames(cfg config.Config) []string {
	names := make([]string, len(cfg.Stages))
	for i, s := range cfg.Stages {
		names[i] = s.Name
	}
	return names
}

// CheckStages fails when a project stage takes the name of a built-in tool, which `-t` could then
// no longer tell apart.
func CheckStages(cfg config.Config) error {
	var problems []string
	for _, s := range cfg.Stages {
		if _, builtin := FromName(s.Name); builtin {
			problems = append(problems, fmt.Sprintf("stage `%s` has the name of a built-in tool", s.Name))
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// Names lists every tool name in execution order.
func Names() []string {
	catalogue := Catalogue()
	names := make([]string, len(catalogue))
	for i, tool := range catalogue {
		names[i] = tool.Name
	}
	return names
}

// Step is the pipeline step for the tool at catalogue position rank.
func (t Tool) Step(rank int) pipeline.Step {
	return pipeline.Step{Name: t.Name, Phase: t.Phase, Rank: rank}
}

func indexOf(catalogue []Tool, name string) int {
	for i, tool := range catalogue {
		if tool.Name == name {
			return i
		}
	}
	return -1
}

// Context is what a run tells its executor about the project and the invocation.
type Context struct {
	// Root is the project root.
	Root string
	// Scope is the paths the run is limited to, relative to Root; empty means the whole project.
	Scope []string
	// Selected names the tools of the run, in order; the test and coverage steps share one test
	// run when both are among them.
	Selected []string
	// Today is the date deadlines are measured against.
	Today date.Date
	// Diff is the plan of a diff-mode run (`run --changed`); nil for a full run.
	Diff *changed.Plan
	// Config is the effective configuration.
	Config config.Config
	// ConfigFile is the configuration's path relative to Root.
	ConfigFile string
	// CI reports CI mode: autofix, then fail if the working tree changed.
	CI bool
	// Fix reports whether the format phase may modify files.
	Fix bool
	// Shard, when Count is above zero, makes the test step run only its share of each module's
	// packages and write the coverage profile of that share into CoverageOut.
	Shard Shard
	// CoverageOut is the directory a sharded run leaves its coverage profiles in.
	CoverageOut string
	// MergeCoverage, when set, is the directory of the profiles every shard left: the coverage
	// step judges their merge, and the test step does not run.
	MergeCoverage string
}

// Shard is one slice of a test run split across machines: Index of Count, counted from 1.
type Shard struct {
	Index, Count int
}

// Sharded reports whether the run is one shard of several.
func (s Shard) Sharded() bool { return s.Count > 0 }

// Pending is the executor for a step no engine is built for. It fails every step, saying
// so, so an unbuilt defence is never reported as passing.
type Pending struct{}

// Run fails the step.
func (Pending) Run(pipeline.Step) pipeline.Outcome {
	return pipeline.Outcome{Kind: pipeline.KindFailed, Reason: "not implemented yet"}
}

// Steps lists every step of the gate in execution order, as the defence listing reports them: per
// phase, the built-in tools first and then the project's own stages in declared order.
func Steps(cfg config.Config) []defences.Step {
	var steps []defences.Step
	for _, phase := range []pipeline.Phase{pipeline.PhaseFormat, pipeline.PhaseDetectors, pipeline.PhaseRunners} {
		for _, tool := range Catalogue() {
			if tool.Phase == phase {
				steps = append(steps, defences.Step{Name: tool.Name, Phase: phase.String(), Enabled: tool.Enabled(cfg.Tools)})
			}
		}
		for _, s := range cfg.Stages {
			if s.Phase == phase.String() {
				steps = append(steps, defences.Step{Name: s.Name, Phase: s.Phase, Project: true, Enabled: true})
			}
		}
	}
	return steps
}
