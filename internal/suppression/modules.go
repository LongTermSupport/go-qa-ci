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
		if imported.test {
			continue
		}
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
	var outside []mount
	for _, m := range mounts {
		if m.prefix == "" {
			dir := inProject(top, m.dir)
			main = append(main, filepath.ToSlash(dir))
			if filepath.IsAbs(dir) || escapes(dir) {
				outside = append(outside, outsideReplaces(top, dir)...)
			}
		}
	}
	var named []mount
	for _, m := range slices.Concat(mounts, outside) {
		if slices.Contains(main, m.only) {
			m.only = ""
		}
		if m.prefix == "" {
			if data, err := readModule(top, m.dir); err == nil {
				m.prefix = modfile.ModulePath(data)
			}
		}
		if m.prefix != "" {
			named = append(named, m)
		}
	}
	return named
}

// inProject writes a directory of the project given as an absolute path relative to the root, as
// the walk names it. Any other directory is returned as it is.
func inProject(top, dir string) string {
	if !filepath.IsAbs(dir) {
		return dir
	}
	abs, err := filepath.Abs(top)
	if err != nil {
		return dir
	}
	if rel, err := filepath.Rel(abs, dir); err == nil && !escapes(rel) {
		return rel
	}
	return dir
}

// escapes reports whether a relative path leads out of the directory it starts from.
func escapes(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// outsideReplaces are the replace directives of a use module outside the project, which the walk
// does not reach and go applies to the whole build. go itself fails on a file it cannot read.
func outsideReplaces(top, dir string) []mount {
	data, readErr := readModule(top, dir)
	if readErr != nil {
		return nil
	}
	file, parseErr := modfile.Parse(moduleFile, data, nil)
	if parseErr != nil {
		return nil
	}
	return replaced(filepath.ToSlash(dir), "", file.Replace)
}

// readModule reads the go.mod of a directory that a go.work use entry names.
func readModule(top, dir string) ([]byte, error) {
	return os.ReadFile(filepath.Join(under(top, dir), moduleFile))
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
		if realTop, err := filepath.EvalSymlinks(top); err == nil {
			top = realTop
		}
	}
	below, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	parts := strings.Split(filepath.ToSlash(below), "/")
	return slices.ContainsFunc(parts, leftOut) || hiddenInProject(top, target, parts)
}

// hiddenInProject reports whether the target is a directory of the project that is a dot-directory
// or below one, or below a vendor directory. ./... leaves both out, and no gate reads a directory
// outside the project whatever its name. parts is the way from the mount's base; where that way
// goes up, the way from the root is judged instead, so no name above the root counts.
func hiddenInProject(top, target string, parts []string) bool {
	fromTop, err := filepath.Rel(top, target)
	if err != nil || escapes(fromTop) {
		return false
	}
	if parts[0] == ".." {
		parts = strings.Split(filepath.ToSlash(fromTop), "/")
	}
	for i, name := range parts {
		if name != "." && strings.HasPrefix(name, ".") || name == vendorDir && i < len(parts)-1 {
			return true
		}
	}
	return false
}

// leftOut reports whether ./... leaves out a directory of this name wherever it is. A name starting
// with a dot is left out too but cannot be imported, so it is judged only of where an import leads.
func leftOut(name string) bool {
	return name == "testdata" || strings.HasPrefix(name, "_")
}
