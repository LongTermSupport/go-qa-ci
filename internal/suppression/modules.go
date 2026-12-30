package suppression

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/LongTermSupport/go-qa-ci/internal/root"
)

const (
	moduleFile = "go.mod"
	workFile   = "go.work"
)

// mount is a place go finds packages: what is imported below prefix is read from dir. What ./...
// leaves out is judged from base, the directory of the file that says so. Both directories are
// relative to the root unless a replace directive names an absolute one.
type mount struct {
	// prefix is empty for a go.work use entry, whose module's go.mod names it.
	prefix, dir, base string
	// only names the module whose files alone the mount serves, by its directory: a replace
	// directive of a go.mod holds for that module, unless go builds it as a main module. Empty
	// serves every file.
	only string
	// module marks the mount that a go.mod makes of its own directory.
	module bool
}

// isModuleFile reports whether the file says where go finds packages. Such a file is read
// whatever the scope, since an import is judged by it.
func isModuleFile(name string) bool { return name == moduleFile || name == workFile }

// declared joins the directory a go.mod or go.work file names to the file's own directory.
func declared(base, named string) string {
	target := filepath.FromSlash(named)
	if filepath.IsAbs(target) {
		return target
	}
	return filepath.Join(filepath.FromSlash(base), target)
}

func replaced(base, only string, replaces []*modfile.Replace) []mount {
	var mounts []mount
	for _, r := range replaces {
		// A replacement by another module version is not a directory of this project.
		if modfile.IsDirectoryPath(r.New.Path) {
			mounts = append(mounts, mount{prefix: r.Old.Path, dir: declared(base, r.New.Path), base: base, only: only})
		}
	}
	return mounts
}

// scanGoMod keeps the module's path from a file that does not parse, since imports are judged by
// it whatever else the file says.
func scanGoMod(name string, data []byte) fileScan {
	base := path.Dir(name)
	mounts := []mount{{prefix: modfile.ModulePath(data), dir: base, base: base, module: true}}
	file, err := modfile.Parse(name, data, nil)
	if err != nil {
		return fileScan{problem: err.Error(), mounts: mounts}
	}
	return fileScan{mounts: append(mounts, replaced(base, base, file.Replace)...)}
}

func scanGoWork(name string, data []byte) fileScan {
	file, err := modfile.ParseWork(name, data, nil)
	if err != nil {
		return unparseable(err)
	}
	base := path.Dir(name)
	mounts := replaced(base, "", file.Replace)
	for _, use := range file.Use {
		mounts = append(mounts, mount{dir: declared(base, use.Path), base: base})
	}
	return fileScan{mounts: mounts}
}

// uncheckedImports are the imports of a package that ./... leaves out: it is compiled into the
// program, and no gate that takes ./... ever reads it.
func uncheckedImports(top string, imports []goImport, mounts []mount) []Suppression {
	named := namedMounts(top, mounts)
	var found []Suppression
	for _, imported := range imports {
		own := moduleOf(path.Dir(imported.as.Path), named)
		if slices.ContainsFunc(named, func(m mount) bool {
			return (m.only == "" || m.only == own) && leadsLeftOut(top, imported.path, m)
		}) {
			found = append(found, imported.as)
		}
	}
	return found
}

// moduleOf is the directory of the module that dir is in: the nearest one up with a go.mod.
func moduleOf(dir string, mounts []mount) string {
	for {
		if dir == "." || slices.ContainsFunc(mounts, func(m mount) bool { return m.module && m.dir == dir }) {
			return dir
		}
		dir = path.Dir(dir)
	}
}

// reportable says whether a file that does not parse is a finding. A module file below the root
// may be a template or a scaffold that go never loads, and go itself fails on one that it does.
func reportable(name string, scope []string) bool {
	return !isModuleFile(path.Base(name)) || path.Dir(name) == "." && root.InScope(name, scope)
}

// namedMounts gives each go.work use entry the module path of its go.mod. An entry without a
// readable one has none, and go builds nothing through it. The replace directives of the root's
// module and of each use entry's hold for the whole build.
func namedMounts(top string, mounts []mount) []mount {
	main := []string{"."}
	for _, m := range mounts {
		if m.prefix == "" {
			main = append(main, filepath.ToSlash(m.dir))
		}
	}
	var named []mount
	for _, m := range mounts {
		if slices.Contains(main, m.only) {
			m.only = ""
		}
		if m.prefix == "" {
			if data, err := os.ReadFile(filepath.Join(under(top, m.dir), moduleFile)); err == nil {
				m.prefix = modfile.ModulePath(data)
			}
		}
		if m.prefix != "" {
			named = append(named, m)
		}
	}
	return named
}

func under(top, dir string) string {
	if filepath.IsAbs(dir) {
		return dir
	}
	return filepath.Join(top, dir)
}

// leadsLeftOut reports whether the import, found through m, is read from a directory ./...
// leaves out, by its name or by where a symbolic link leads.
func leadsLeftOut(top, imported string, m mount) bool {
	rest, inside := strings.CutPrefix(imported, m.prefix+"/")
	if imported == m.prefix {
		rest, inside = "", true
	}
	if !inside {
		return false
	}
	// The name the import uses counts, wherever a link of that name leads.
	if rest != "" && slices.ContainsFunc(strings.Split(rest, "/"), leftOut) {
		return true
	}
	base := under(top, m.base)
	target := filepath.Join(under(top, m.dir), filepath.FromSlash(rest))
	// Both are resolved or neither, so that one is still relative to the other.
	realBase, baseErr := filepath.EvalSymlinks(base)
	realTarget, targetErr := filepath.EvalSymlinks(target)
	if baseErr == nil && targetErr == nil {
		base, target = realBase, realTarget
	}
	below, err := filepath.Rel(base, target)
	return err == nil && slices.ContainsFunc(strings.Split(filepath.ToSlash(below), "/"), leftOut)
}

// leftOut reports whether ./... leaves out a directory of this name. A name starting with a dot is
// left out too, and cannot be imported.
func leftOut(name string) bool {
	return name == "testdata" || strings.HasPrefix(name, "_")
}
