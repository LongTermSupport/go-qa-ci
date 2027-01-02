package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/LongTermSupport/go-qa-ci/internal/glob"
)

const maxPercent = 100

// Load reads the configuration for root. Without explicit, qa/go-qa.toml is read when present and
// the defaults apply otherwise; an explicit file must exist. Every problem found is reported in
// one error.
func Load(root, explicit string) (Config, error) {
	shown := DefaultPath
	if explicit != "" {
		var err error
		if shown, err = RootRelative(root, explicit); err != nil {
			return Config{}, err
		}
	}
	data, err := readInRoot(root, shown)
	switch {
	case errors.Is(err, os.ErrNotExist) && explicit == "":
		return Default(), nil
	case err != nil:
		return Config{}, fmt.Errorf("%s: %w", shown, err)
	}
	cfg, err := decode(data)
	if err != nil {
		return Config{}, fmt.Errorf("%s: %w", shown, err)
	}
	if problems := cfg.problems(root); len(problems) > 0 {
		return Config{}, fmt.Errorf("%s: %s", shown, strings.Join(problems, "; "))
	}
	// Steps and the run's scope match module directories as text.
	for i, module := range cfg.Modules {
		cfg.Modules[i] = path.Clean(module)
	}
	return cfg, nil
}

// RootRelative turns an explicit --config value into the root-relative form the rest of the tool
// compares against: an absolute path is accepted when it lies inside the root.
// An empty explicit gives DefaultPath; the result is slash-separated.
func RootRelative(root, explicit string) (string, error) {
	switch {
	case explicit == "":
		return DefaultPath, nil
	case !filepath.IsAbs(explicit):
		return filepath.ToSlash(filepath.Clean(explicit)), nil
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("resolve root: %w", err)
	}
	rel, err := filepath.Rel(absRoot, explicit)
	if err != nil || !filepath.IsLocal(rel) {
		return "", fmt.Errorf("--config %s is outside the root %s; give a file inside it", explicit, absRoot)
	}
	return filepath.ToSlash(rel), nil
}

// readInRoot reads a file that must lie inside root.
func readInRoot(root, rel string) ([]byte, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("open root: %w", err)
	}
	data, readErr := dir.ReadFile(rel)
	if closeErr := dir.Close(); readErr == nil && closeErr != nil {
		return nil, fmt.Errorf("close root: %w", closeErr)
	}
	if readErr != nil {
		return nil, fmt.Errorf("read: %w", readErr)
	}
	return data, nil
}

// decode applies data over the defaults, rejecting unknown keys.
func decode(data []byte) (Config, error) {
	data, err := expandRecordShorthand(data)
	if err != nil {
		return Config{}, err
	}
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return Config{}, fmt.Errorf("invalid TOML: %w", err)
	}
	if spelling := spellingProblems(raw, reflect.TypeFor[Config]()); len(spelling) > 0 {
		return Config{}, errors.New(strings.Join(spelling, "; "))
	}
	cfg := Default()
	dec := toml.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		var strict *toml.StrictMissingError
		if errors.As(err, &strict) {
			keys := make([]string, 0, len(strict.Errors))
			for _, e := range strict.Errors {
				keys = append(keys, fmt.Sprintf("%q", strings.Join(e.Key(), ".")))
			}
			return Config{}, fmt.Errorf("unknown key %s", strings.Join(keys, ", "))
		}
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// expandRecordShorthand rewrites `record = "<path>"` into `[record] path = "<path>"`, so that the
// table is decoded (and its unknown keys rejected) by the one decoder. Any other document is
// returned unchanged.
func expandRecordShorthand(data []byte) ([]byte, error) {
	var raw map[string]any
	if err := toml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("invalid TOML: %w", err)
	}
	switch record := raw["record"].(type) {
	case nil, map[string]any:
		return data, nil
	case string:
		raw["record"] = map[string]any{"path": record}
		expanded, err := toml.Marshal(raw)
		if err != nil {
			return nil, fmt.Errorf("record: %w", err)
		}
		return expanded, nil
	default:
		return nil, fmt.Errorf("record must be a path or a table, found %T", record)
	}
}

// problems checks the values the decoder cannot: ranges, coherent caps, and paths that stay inside
// the root.
func (c Config) problems(root string) []string {
	var problems []string
	if c.Coverage.FailUnderStatements < 0 || c.Coverage.FailUnderStatements > maxPercent {
		problems = append(problems, fmt.Sprintf("coverage.fail_under_statements must be between 0 and %d", maxPercent))
	}
	if c.Mutants.ThresholdEfficacy < 0 || c.Mutants.ThresholdEfficacy > maxPercent {
		problems = append(problems, fmt.Sprintf("mutants.threshold_efficacy must be between 0 and %d", maxPercent))
	}
	if c.Mutants.Workers < 0 {
		problems = append(problems, "mutants.workers must be 0 (gremlins' default) or more")
	}
	if !c.Mutants.Mode.Valid() {
		problems = append(problems, fmt.Sprintf("mutants.mode %q is unknown (want off, diff or full)", c.Mutants.Mode))
	}
	if c.Test.Timeout != "" {
		if d, err := time.ParseDuration(c.Test.Timeout); err != nil || d <= 0 {
			problems = append(problems, fmt.Sprintf("test.timeout %q must be a positive Go duration such as \"30m\"", c.Test.Timeout))
		}
	}
	if !c.Test.SlowPackages.Valid() {
		problems = append(problems, fmt.Sprintf("test.slow_packages %q is unknown (want report or block)", c.Test.SlowPackages))
	}
	if c.Test.PackageParallelism < 0 {
		problems = append(problems, fmt.Sprintf("test.package_parallelism %d must be 0 (go's default) or a positive integer", c.Test.PackageParallelism))
	}
	if c.Test.TestParallelism < 0 {
		problems = append(problems, fmt.Sprintf("test.test_parallelism %d must be 0 (go's default) or a positive integer", c.Test.TestParallelism))
	}
	problems = append(problems, c.readProblems()...)
	problems = append(problems, c.Record.Problems()...)
	for _, ref := range []struct{ key, value string }{{"record.history_base", c.Record.HistoryBase}, {"mutants.base", c.Mutants.Base}, {"bash_limits.base", c.BashLimits.Base}} {
		if strings.HasPrefix(ref.value, "-") {
			problems = append(problems, fmt.Sprintf("%s %q must be a git ref, not an option", ref.key, ref.value))
		}
	}
	local := map[string]string{"record.path": c.Record.Path, "docs_dir": c.DocsDir, "go_deps.allowlist": c.GoDeps.Allowlist, "bash_limits.allowlist": c.BashLimits.Allowlist}
	if c.Summary.File != "" {
		local["summary.file"] = c.Summary.File
	}
	for _, key := range slices.Sorted(maps.Keys(local)) {
		value := local[key]
		if !filepath.IsLocal(value) {
			problems = append(problems, fmt.Sprintf("%s %q must be a relative path inside the root", key, value))
		}
	}
	problems = append(problems, c.BashLimits.problems()...)
	problems = append(problems, c.analyzerProblems(root)...)
	problems = append(problems, c.stageProblems()...)
	for _, module := range c.Modules {
		switch {
		case !filepath.IsLocal(module):
			problems = append(problems, fmt.Sprintf("modules entry %q must be a relative path inside the root", module))
		case linked(root, module):
			problems = append(problems, fmt.Sprintf("modules entry %q is or passes through a symbolic link, which the scans do not follow; name the module's own directory", module))
		case !isFile(filepath.Join(root, module, "go.mod")):
			problems = append(problems, fmt.Sprintf("modules entry %q has no go.mod", module))
		}
	}
	return append(problems, c.leftOutProblems()...)
}

// readProblems checks the declarations of the files tests read.
func (c Config) readProblems() []string {
	var problems []string
	for _, read := range c.Test.Reads {
		if len(read.Files) == 0 || len(read.Packages) == 0 {
			problems = append(problems, "test.reads needs both files and packages")
		}
		for _, pattern := range read.Files {
			if !filepath.IsLocal(pattern) || path.Clean(pattern) != pattern || glob.Valid(pattern) != nil {
				problems = append(problems, fmt.Sprintf("test.reads files entry %q must be a path pattern inside the root, written without ./ or a trailing slash", pattern))
			}
		}
		for _, dir := range read.Packages {
			if !filepath.IsLocal(dir) {
				problems = append(problems, fmt.Sprintf("test.reads packages entry %q must be a relative path inside the root", dir))
			}
		}
	}
	return problems
}

// linked reports whether dir, a local path below root, is or passes through a symbolic link. The
// root itself may be one. A part that cannot be read is left to the check for go.mod.
func linked(root, dir string) bool {
	for at := filepath.Clean(dir); at != "."; at = filepath.Dir(at) {
		info, err := os.Lstat(filepath.Join(root, at))
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

// leftOutProblems checks that every module left out is named by a pattern that parses, with its
// reason.
func (c Config) leftOutProblems() []string {
	var problems []string
	for _, m := range c.ModulesLeftOut {
		if m.Path == "" || glob.Valid(m.Path) != nil {
			problems = append(problems, fmt.Sprintf("modules_left_out path %q does not parse as a path pattern", m.Path))
		}
		if strings.TrimSpace(m.Reason) == "" {
			problems = append(problems, fmt.Sprintf("modules_left_out %q needs a reason", m.Path))
		}
	}
	return problems
}

// analyzerProblems checks the analyzer driver and the module that holds it.
func (c Config) analyzerProblems(root string) []string {
	var problems []string
	module := c.Analyzers.Module
	switch driver := c.Analyzers.Driver; {
	case driver == "":
	case !strings.HasPrefix(driver, "./") || !filepath.IsLocal(driver):
		problems = append(problems, fmt.Sprintf("analyzers.driver %q must be a package inside the module (the root when analyzers.module is unset), written like ./internal/qa/vetdriver", driver))
	case (module == "" || filepath.IsLocal(module)) && linked(filepath.Join(root, module), driver):
		problems = append(problems, fmt.Sprintf("analyzers.driver %q is or passes through a symbolic link, which the scans do not follow; name the package's own directory", driver))
	}
	switch {
	case module == "":
	case !filepath.IsLocal(module):
		problems = append(problems, fmt.Sprintf("analyzers.module %q must be a relative path inside the root", module))
	case linked(root, module):
		problems = append(problems, fmt.Sprintf("analyzers.module %q is or passes through a symbolic link, which the scans do not follow; name the module's own directory", module))
	case !isFile(filepath.Join(root, module, "go.mod")):
		problems = append(problems, fmt.Sprintf("analyzers.module %q has no go.mod", module))
	case c.Analyzers.Driver == "":
		problems = append(problems, fmt.Sprintf("analyzers.module %q needs analyzers.driver, the package in it that is the driver", module))
	}
	return problems
}

// stageProblems checks the project stages and resolvers.
func (c Config) stageProblems() []string {
	var problems []string
	names := map[string]bool{}
	for _, s := range c.Stages {
		problems = append(problems, s.Problems()...)
		if names[s.Name] {
			problems = append(problems, fmt.Sprintf("stage `%s` is declared twice", s.Name))
		}
		names[s.Name] = true
	}
	for _, r := range c.Resolvers {
		if strings.TrimSpace(r.Matches) == "" {
			problems = append(problems, "resolver has no `matches`")
		} else if err := glob.Valid(r.Matches); err != nil {
			problems = append(problems, fmt.Sprintf("resolver `%s`: %v", r.Matches, err))
		}
		if strings.TrimSpace(r.Text) == "" {
			problems = append(problems, fmt.Sprintf("resolver `%s` has no text", r.Matches))
		}
	}
	return problems
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
