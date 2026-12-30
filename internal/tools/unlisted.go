package tools

import (
	"context"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/glob"
)

// unlistedModules is a finding for every module of the project that no per-module step reads: it
// holds Go, and it is not listed, not used by a go.work and not left out with a reason. Modules go
// itself leaves out (testdata, vendor, a name starting with "." or "_") and git-ignored ones are
// no part of the project.
func (e Executor) unlistedModules() ([]finding.Finding, error) {
	ignored, err := gitscope.Ignored(context.Background(), e.Ctx.Root)
	if err != nil {
		return nil, err
	}
	project := os.DirFS(e.Ctx.Root)
	modules, goDirs, err := goTree(project, ignored)
	if err != nil {
		return nil, err
	}
	holding := map[string]bool{}
	for dir := range goDirs {
		for ; dir != "."; dir = path.Dir(dir) {
			if modules[dir] {
				holding[dir] = true
				break
			}
		}
	}
	checked := e.checkedModules(project)
	var findings []finding.Finding
	for _, dir := range slices.Sorted(maps.Keys(holding)) {
		if checked[dir] || e.leftOutModule(dir) || !parses(project, path.Join(dir, "go.mod")) {
			continue
		}
		findings = append(findings, finding.Finding{
			Rule: builtin.ModuleUnlisted,
			Path: path.Join(dir, "go.mod"),
			Message: "no per-module step reads this module: list its directory under `modules`, " +
				"or leave it out under `modules_left_out` with the reason",
		})
	}
	return findings, nil
}

// goTree is the directories of the project that hold a go.mod, and those that hold a Go file.
func goTree(project fs.FS, ignored []string) (modules, goDirs map[string]bool, err error) {
	modules, goDirs = map[string]bool{}, map[string]bool{}
	err = fs.WalkDir(project, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		base := entry.Name()
		if entry.IsDir() {
			if base == "testdata" || base == "vendor" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") ||
				gitscope.Under(name, ignored) {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case gitscope.Under(name, ignored):
		case base == "go.mod":
			modules[path.Dir(name)] = true
		case strings.HasSuffix(base, ".go"):
			goDirs[path.Dir(name)] = true
		}
		return nil
	})
	return modules, goDirs, err
}

// checkedModules are the module directories some step reads: the listed ones, and those a go.work
// of the root or of a listed module uses.
func (e Executor) checkedModules(project fs.FS) map[string]bool {
	checked := map[string]bool{}
	for _, module := range e.testModules() {
		dir := path.Clean(module)
		checked[dir] = true
		for _, used := range usedByWork(project, e.Ctx.Root, dir) {
			checked[used] = true
		}
	}
	return checked
}

// tidyModules is the modules whose go.mod the mod step checks: the run's modules, and every module
// of the project that a go.work of one of them uses. The root's ./... builds such a module, and
// nothing else reads its go.mod.
func (e Executor) tidyModules() []string {
	project := os.DirFS(e.Ctx.Root)
	modules := e.modules()
	for _, module := range e.modules() {
		for _, used := range usedByWork(project, e.Ctx.Root, path.Clean(module)) {
			if used == "." || slices.Contains(modules, used) {
				continue
			}
			if _, err := fs.Stat(project, path.Join(used, "go.mod")); err == nil {
				modules = append(modules, used)
			}
		}
	}
	return modules
}

// usedByWork is the directories, from the root, that the go.work in dir uses. There is none where
// dir has no go.work; go itself fails on one it cannot parse.
func usedByWork(project fs.FS, root, dir string) []string {
	name := path.Join(dir, "go.work")
	data, readErr := fs.ReadFile(project, name)
	if readErr != nil {
		return nil
	}
	work, parseErr := modfile.ParseWork(name, data, nil)
	if parseErr != nil {
		return nil
	}
	var used []string
	for _, use := range work.Use {
		if !filepath.IsAbs(use.Path) {
			used = append(used, path.Join(dir, use.Path))
			continue
		}
		absolute, absErr := filepath.Abs(root)
		if absErr != nil {
			continue
		}
		if rel, relErr := filepath.Rel(absolute, use.Path); relErr == nil {
			used = append(used, filepath.ToSlash(rel))
		}
	}
	return used
}

// leftOutModule reports whether the configuration leaves the module in dir out. The patterns were
// checked when the configuration was loaded.
func (e Executor) leftOutModule(dir string) bool {
	return slices.ContainsFunc(e.Ctx.Config.ModulesLeftOut, func(m config.LeftOutModule) bool {
		matched, err := glob.Match(m.Path, dir)
		return err == nil && matched
	})
}

// parses reports whether go could load the go.mod: one that does not parse is a template or a
// scaffold, which nothing builds.
func parses(project fs.FS, name string) bool {
	data, readErr := fs.ReadFile(project, name)
	if readErr != nil {
		return false
	}
	_, parseErr := modfile.Parse(name, data, nil)
	return parseErr == nil
}
