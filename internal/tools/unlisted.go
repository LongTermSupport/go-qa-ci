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
// itself leaves out (testdata, vendor, a name starting with "." or "_"), git-ignored ones and those
// of another repository are no part of the project.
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
		if checked[dir] || e.leftOutModule(dir) {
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
			goDirs[path.Dir(name)] = true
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

// usedModules is the modules whose go.mod the mod step checks beside the run's own: each module of
// the project that a go.work of one of those uses, with the module paths of that workspace. The
// filters are those of goTree, and a module the configuration leaves out is left out here too.
func (e Executor) usedModules() (used []string, siblings map[string][]string, err error) {
	ignored, err := gitscope.Ignored(context.Background(), e.Ctx.Root)
	if err != nil {
		return nil, nil, err
	}
	project := os.DirFS(e.Ctx.Root)
	listed := e.modules()
	siblings = map[string][]string{}
	for _, module := range listed {
		members := usedByWork(project, e.Ctx.Root, path.Clean(module))
		paths := modulePaths(project, members)
		for _, dir := range members {
			if dir == "." || slices.Contains(listed, dir) || slices.Contains(used, dir) ||
				!ours(project, dir, ignored) || e.leftOutModule(dir) {
				continue
			}
			if _, statErr := fs.Stat(project, path.Join(dir, "go.mod")); statErr == nil {
				used = append(used, dir)
				siblings[dir] = paths
			}
		}
	}
	return used, siblings, nil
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
