// Package ci reads a project's CI workflows for the defects that make Go redo work whose inputs did
// not change.
package ci

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
)

const (
	workflowsDir = ".github/workflows"
	// defaultCacheKey is the file actions/setup-go hashes for its cache key when the step names none.
	defaultCacheKey = "go.sum"
	setupGoAction   = "actions/setup-go@"
)

// Options are the project facts the scan uses.
type Options struct {
	// Modules are the root-relative directories of the project's Go modules besides the root, named
	// in the advice a finding gives.
	Modules []string
}

type workflow struct {
	Jobs map[string]struct {
		Steps []step `yaml:"steps"`
	} `yaml:"jobs"`
}

type step struct {
	Uses string         `yaml:"uses"`
	With map[string]any `yaml:"with"`
	// Line is where the step starts in the file.
	Line int `yaml:"-"`
}

// UnmarshalYAML reads a step and remembers its line.
func (s *step) UnmarshalYAML(node *yaml.Node) error {
	type plain step
	var p plain
	if err := node.Decode(&p); err != nil {
		return fmt.Errorf("decoding a step: %w", err)
	}
	*s = step(p)
	s.Line = node.Line
	return nil
}

// Scan reads every workflow under .github/workflows of root and reports each actions/setup-go step
// that caches, as it does by default, on a key that matches no file. setup-go keys its cache on
// the files cache-dependency-path names, else on go.sum at the repository root; when none exists
// it has nothing to key on, so the module and build caches are never restored and every run
// downloads and rebuilds from cold. A key that holds a GitHub expression cannot be judged and is
// not.
func Scan(root string, opts Options) ([]finding.Finding, error) {
	repo := os.DirFS(root)
	files, err := workflowFiles(repo)
	if err != nil {
		return nil, err
	}
	var repoFiles []string
	var findings []finding.Finding
	for _, file := range files {
		data, err := fs.ReadFile(repo, file)
		if err != nil {
			return nil, fmt.Errorf("reading %s: %w", file, err)
		}
		var w workflow
		if err = yaml.Unmarshal(data, &w); err != nil {
			return nil, fmt.Errorf("parsing %s: %w", file, err)
		}
		for _, s := range w.steps() {
			patterns, judged := cacheKey(s)
			if !judged {
				continue
			}
			if repoFiles == nil {
				if repoFiles, err = publishedFiles(root, repo); err != nil {
					return nil, err
				}
			}
			if !anyMatch(patterns, repoFiles) {
				findings = append(findings, unkeyed(file, s, patterns, opts))
			}
		}
	}
	slices.SortFunc(findings, func(a, b finding.Finding) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	return findings, nil
}

// workflowFiles lists the workflow files of the repository, sorted; none is not an error.
func workflowFiles(repo fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(repo, workflowsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading %s: %w", workflowsDir, err)
	}
	var files []string
	for _, entry := range entries {
		if ext := path.Ext(entry.Name()); !entry.IsDir() && (ext == ".yml" || ext == ".yaml") {
			files = append(files, path.Join(workflowsDir, entry.Name()))
		}
	}
	slices.Sort(files)
	return files, nil
}

// steps is every step of every job.
func (w workflow) steps() []step {
	var all []step
	for _, name := range slices.Sorted(maps.Keys(w.Jobs)) {
		all = append(all, w.Jobs[name].Steps...)
	}
	return all
}

func unkeyed(file string, s step, patterns []string, opts Options) finding.Finding {
	return finding.Finding{
		Rule: builtin.CISetupGoCache, Path: file, Line: s.Line,
		Message: fmt.Sprintf("setup-go keys its cache on %s, which matches no file, so it has nothing to hash and the module and build caches are not restored; "+
			"set cache-dependency-path to the module's go.sum (%s)", quoted(patterns), advice(opts.Modules)),
	}
}

// cacheKey is the patterns setup-go hashes for a step that caches, and whether the step can be
// judged: not a setup-go step, one with the cache off, or one whose key is an expression is not.
func cacheKey(s step) (patterns []string, judged bool) {
	if !strings.HasPrefix(s.Uses, setupGoAction) {
		return nil, false
	}
	if cachesByDefaultNever(s.Uses) {
		if c, set := s.With["cache"]; !set || !strings.EqualFold(strings.TrimSpace(fmt.Sprint(c)), "true") {
			return nil, false
		}
	}
	if c, set := s.With["cache"]; set {
		text := strings.TrimSpace(fmt.Sprint(c))
		if strings.EqualFold(text, "false") || strings.Contains(text, "${{") {
			return nil, false
		}
	}
	patterns = []string{defaultCacheKey}
	if value, set := s.With["cache-dependency-path"]; set {
		// actions/glob takes one pattern per line, a line starting with # being a comment; an empty
		// input is unset.
		if lines := patternLines(fmt.Sprint(value)); len(lines) > 0 {
			patterns = lines
		}
	}
	if slices.ContainsFunc(patterns, func(p string) bool { return strings.Contains(p, "${{") }) {
		return nil, false
	}
	return patterns, true
}

// cachesByDefaultNever reports a setup-go version that does not cache unless asked: before v4 the
// cache input was off by default. A sha pin cannot be judged and is taken to cache.
func cachesByDefaultNever(uses string) bool {
	_, ref, _ := strings.Cut(uses, "@")
	major, _, _ := strings.Cut(ref, ".")
	return major == "v1" || major == "v2" || major == "v3"
}

// patternLines is the patterns of a cache-dependency-path value: one per line, blank lines and
// comments dropped.
func patternLines(value string) []string {
	var lines []string
	for line := range strings.SplitSeq(value, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

// publishedFiles is the files of the repository at root that another checkout would hold: those of
// listFiles that git does not ignore.
func publishedFiles(root string, repo fs.FS) ([]string, error) {
	ignored, err := gitscope.Ignored(context.Background(), root)
	if err != nil {
		return nil, fmt.Errorf("finding what git ignores: %w", err)
	}
	files, err := listFiles(repo)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, func(file string) bool { return gitscope.Under(file, ignored) }), nil
}

// listFiles is every file of the repository, slash-separated, but those under .git.
func listFiles(repo fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(repo, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // a directory that cannot be read holds nothing the checkout would
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return fs.SkipDir
			}
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the repository: %w", err)
	}
	return files, nil
}

// anyMatch reports whether some file matches some positive pattern; a "!" pattern excludes.
func anyMatch(patterns, files []string) bool {
	var positive, negative []string
	for _, p := range patterns {
		if rest, negated := strings.CutPrefix(p, "!"); negated {
			negative = append(negative, strings.TrimPrefix(rest, "./"))
		} else {
			positive = append(positive, strings.TrimPrefix(p, "./"))
		}
	}
	return slices.ContainsFunc(files, func(f string) bool {
		return slices.ContainsFunc(positive, func(p string) bool { return glob(p, f) }) &&
			!slices.ContainsFunc(negative, func(p string) bool { return glob(p, f) })
	})
}

// glob matches a slash-separated file against a pattern whose "**" segment matches any number of
// directories and whose other segments are path.Match patterns.
func glob(pattern, file string) bool {
	return globSegments(strings.Split(pattern, "/"), strings.Split(file, "/"))
}

func globSegments(pattern, file []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for skip := 0; skip <= len(file); skip++ {
				if globSegments(pattern[1:], file[skip:]) {
					return true
				}
			}
			return false
		}
		if len(file) == 0 {
			return false
		}
		if ok, err := path.Match(pattern[0], file[0]); err != nil || !ok {
			return false
		}
		pattern, file = pattern[1:], file[1:]
	}
	// A pattern that names a directory matches the files below it.
	return true
}

func quoted(patterns []string) string {
	parts := make([]string, len(patterns))
	for i, p := range patterns {
		parts[i] = fmt.Sprintf("%q", p)
	}
	return strings.Join(parts, ", ")
}

// advice names the go.sum files to key on.
func advice(modules []string) string {
	if len(modules) == 0 {
		return "for a module in sub/, sub/go.sum"
	}
	sums := make([]string, len(modules))
	for i, m := range modules {
		sums[i] = path.Join(m, "go.sum")
	}
	return "this project's modules have " + strings.Join(sums, ", ")
}
