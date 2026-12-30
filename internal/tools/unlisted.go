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
// holds Go, and it is not listed and not left out with a reason. Modules go
// itself leaves out (testdata, vendor, a name starting with "." or "_"), git-ignored ones and those
// of another repository are no part of the project.
func (e Executor) unlistedModules(unheld []string) ([]finding.Finding, error) {
	ignored, err := gitscope.Ignored(context.Background(), e.Ctx.Root)
	if err != nil {
		return nil, err
	}
	holding, err := holdingGo(os.DirFS(e.Ctx.Root), ignored)
	if err != nil {
		return nil, err
	}
	checked := e.checkedModules()
	var findings []finding.Finding
	for _, dir := range slices.Sorted(maps.Keys(holding)) {
		if checked[dir] || slices.Contains(unheld, dir) || e.leftOutModule(dir) {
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

// holdingGo is the directories of the modules below the root that hold Go, each true where a build
// without the tools tag takes some of it.
func holdingGo(project fs.FS, ignored []string) (map[string]bool, error) {
	modules, goDirs, err := goTree(project, ignored)
	if err != nil {
		return nil, err
	}
	holding := map[string]bool{}
	for dir, built := range goDirs {
		for ; dir != "."; dir = path.Dir(dir) {
			if modules[dir] {
				holding[dir] = holding[dir] || built
				break
			}
		}
	}
	return holding, nil
}

// goTree is the directories of the project that hold a go.mod, and those that hold a Go file, true
// where one there is built without the tools tag.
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
			if goLeavesOut(base) || gitscope.Under(name, ignored) || ownRepository(project, name) {
				return fs.SkipDir
			}
			return nil
		}
		switch {
		case gitscope.Under(name, ignored):
		case base == "go.mod":
			modules[path.Dir(name)] = true
		case strings.HasSuffix(base, ".go"):
			dir := path.Dir(name)
			goDirs[dir] = goDirs[dir] || !needsToolsTag(project, name)
		}
		return nil
	})
	return modules, goDirs, err
}

// ownRepository reports whether dir is another repository: a checked-out submodule or a clone,
// whose code this project's gate does not own.
func ownRepository(project fs.FS, dir string) bool {
	_, err := fs.Stat(project, path.Join(dir, ".git"))
	return err == nil
}

// checkedModules are the module directories some step reads: the listed ones. A go.work that uses a
// module does not add it, as ./... stops at its go.mod.
func (e Executor) checkedModules() map[string]bool {
	checked := map[string]bool{}
	for _, module := range e.testModules() {
		checked[path.Clean(module)] = true
	}
	return checked
}

// workMembers reads each go.work of the listed modules. siblings is, by cleaned directory, the
// module paths of the workspace of each member the mod step checks, which may import them with no
// replace directive; the root is given none. unheld is the members of the project that hold no Go
// but what needs the tools tag: no listing is asked of one, and the mod step checks its go.mod all
// the same.
func (e Executor) workMembers() (siblings map[string][]string, unheld []string, err error) {
	ignored, err := gitscope.Ignored(context.Background(), e.Ctx.Root)
	if err != nil {
		return nil, nil, err
	}
	project := os.DirFS(e.Ctx.Root)
	holding, err := holdingGo(project, ignored)
	if err != nil {
		return nil, nil, err
	}
	listed := e.checkedModules()
	siblings = map[string][]string{}
	for _, module := range e.testModules() {
		members := usedByWork(project, e.Ctx.Root, path.Clean(module))
		paths := modulePaths(project, members)
		for _, dir := range members {
			if dir == "." {
				continue
			}
			if !listed[dir] {
				if holding[dir] || !ours(project, dir, ignored) || e.leftOutModule(dir) {
					continue
				}
				if _, statErr := fs.Stat(project, path.Join(dir, "go.mod")); statErr != nil {
					continue
				}
				if !slices.Contains(unheld, dir) {
					unheld = append(unheld, dir)
				}
			}
			siblings[dir] = paths
		}
	}
	return siblings, unheld, nil
}

// ours reports whether dir is part of the project: inside it, not left out by go or by git, and not
// below another repository's checkout.
func ours(project fs.FS, dir string, ignored []string) bool {
	if !fs.ValidPath(dir) || gitscope.Under(dir, ignored) {
		return false
	}
	for ; dir != "."; dir = path.Dir(dir) {
		if goLeavesOut(path.Base(dir)) || ownRepository(project, dir) {
			return false
		}
	}
	return true
}

// workspacesAboveModules is the directories, from the root, of the go.work that go finds for each
// module of the run (the nearest at or above it), less those that are a module of the run.
func (e Executor) workspacesAboveModules() []string {
	project := os.DirFS(e.Ctx.Root)
	listed := map[string]bool{}
	for _, module := range e.testModules() {
		dir := path.Clean(module)
		if _, err := fs.Stat(project, path.Join(dir, "go.mod")); err == nil {
			listed[dir] = true
		}
	}
	found := map[string]bool{}
	for _, module := range e.testModules() {
		for dir := path.Clean(module); ; dir = path.Dir(dir) {
			if _, err := fs.Stat(project, path.Join(dir, "go.work")); err == nil {
				if !listed[dir] {
					found[dir] = true
				}
				break
			}
			if dir == "." {
				break
			}
		}
	}
	return slices.Sorted(maps.Keys(found))
}

// goLeavesOut reports whether go's ./... leaves out a directory of this name.
func goLeavesOut(base string) bool {
	return base == "testdata" || base == "vendor" || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_")
}

// modulePaths is the module path each of the directories' go.mod declares.
func modulePaths(project fs.FS, dirs []string) []string {
	var paths []string
	for _, dir := range dirs {
		data, err := fs.ReadFile(project, path.Join(dir, "go.mod"))
		if err != nil {
			continue
		}
		if module := modfile.ModulePath(data); module != "" {
			paths = append(paths, module)
		}
	}
	return paths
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
