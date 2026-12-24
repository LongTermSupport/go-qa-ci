package tools

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// unignoredPackages is the package patterns that leave out the packages git ignores (issue 70), or
// nil, every package, where the module has no ignored Go source: then `./...` is exactly right,
// and is kept so a project with nothing ignored runs as it always did.
func (e Executor) unignoredPackages(module string) ([]string, error) {
	dir := e.moduleDir(module)
	ignoredGo, err := gitscope.IgnoredGo(context.Background(), dir)
	if err != nil || len(ignoredGo) == 0 {
		return nil, err
	}
	ignored, err := gitscope.Ignored(context.Background(), dir)
	if err != nil {
		return nil, err
	}
	// -e: a directory whose files do not form one package is reported, not fatal, and it is the
	// ignored directory that holds it.
	out, err := runners.Capture(context.Background(), dir, "go", "list", "-e", "-f", "{{.Dir}}", "./...")
	if err != nil {
		return nil, err
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("go list exited %d in %s: %s", out.Code, displayModule(module), strings.TrimSpace(out.Stderr))
	}
	var patterns []string
	for _, packageDir := range strings.Fields(out.Stdout) {
		rel, relErr := filepath.Rel(dir, packageDir)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		rel = filepath.ToSlash(rel)
		if gitscope.Under(rel, ignored) {
			continue
		}
		pattern := "./" + rel
		if rel == "." {
			pattern = "."
		}
		if !slices.Contains(patterns, pattern) {
			patterns = append(patterns, pattern)
		}
	}
	if len(patterns) == 0 {
		return nil, fmt.Errorf("every package of %s is git-ignored: there is nothing to judge", displayModule(module))
	}
	return patterns, nil
}

// publishedFiles is every file git would publish in module where some Go source is ignored, else
// nil: the files a check that reads the whole module directory is given instead of the directory.
func (e Executor) publishedFiles(module string) ([]string, error) {
	dir := e.moduleDir(module)
	ignoredGo, err := gitscope.IgnoredGo(context.Background(), dir)
	if err != nil || len(ignoredGo) == 0 {
		return nil, err
	}
	return gitscope.Files(context.Background(), dir)
}

// fmtScope is what fmt is given in module, and whether the module is in scope at all: the scope's
// own paths, else every Go file git would publish where some Go is ignored, else the whole module.
func (e Executor) fmtScope(module string) (paths []string, inScope bool, err error) {
	paths, inScope = e.modulePaths(module)
	if !inScope || len(paths) > 0 {
		return paths, inScope, nil
	}
	paths, err = e.unignoredGoFiles(module)
	if err != nil {
		return nil, true, fmt.Errorf("fmt in %s: %w", displayModule(module), err)
	}
	return paths, true, nil
}

// unignoredGoFiles is the Go files fmt is given for a whole module: nil, the whole module, where
// nothing Go is ignored, else the files git would publish.
func (e Executor) unignoredGoFiles(module string) ([]string, error) {
	dir := e.moduleDir(module)
	ignoredGo, err := gitscope.IgnoredGo(context.Background(), dir)
	if err != nil || len(ignoredGo) == 0 {
		return nil, err
	}
	files, err := gitscope.GoFiles(context.Background(), dir)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(files, leftOutByGo), nil
}

// leftOutByGo reports whether Go leaves name out of ./...: a directory called testdata, or one whose
// name starts with _ or ., anywhere on the path. A file list given to fmt must leave them out too,
// or a run in a tree that holds ignored Go formats fixtures that are meant to be malformed.
func leftOutByGo(name string) bool {
	dirs := strings.Split(name, "/")
	for _, dir := range dirs[:len(dirs)-1] {
		if dir == "testdata" || strings.HasPrefix(dir, "_") || (strings.HasPrefix(dir, ".") && dir != ".") {
			return true
		}
	}
	return false
}
