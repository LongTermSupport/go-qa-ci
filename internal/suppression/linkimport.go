package suppression

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
)

// builtExtensions are the files of a package directory that go build reads (go/build's Package).
var builtExtensions = []string{
	".go", ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx",
	".f", ".F", ".for", ".f90", ".s", ".S", ".sx", ".swig", ".swigcxx", ".syso",
}

// linkedImports reports each import that go reads through a symbolic link into what the scan
// does not read: a git-ignored file, .git, or a place outside the project. The walk passes over a
// link to a directory, and does not go into testdata, a vendor tree or what is excluded.
func linkedImports(top string, imports []goImport, mounts []mount, ignored []string) []Unparseable {
	named := namedMounts(top, mounts)
	var found []Unparseable
	for _, imported := range imports {
		own := moduleOf(path.Dir(imported.as.Path), named)
		for _, dir := range importedDirs(top, imported.path, own, named, mounts) {
			if why := withheldBelow(top, dir, ignored); why != "" {
				found = append(found, Unparseable{
					Path:    imported.as.Path,
					Message: "the import of " + imported.path + " reads through a symbolic link " + why + ", which is not read",
					Unread:  true,
				})
				break
			}
		}
	}
	return found
}

// importedDirs are the directories go may read the import from, for a file of the module at own.
func importedDirs(top, imported, own string, named, mounts []mount) []string {
	var dirs []string
	for _, m := range named {
		rest, inside := strings.CutPrefix(imported, m.prefix+"/")
		if imported == m.prefix {
			rest, inside = "", true
		}
		if inside && (m.only == "" || m.only == own) {
			dirs = append(dirs, filepath.Join(under(top, m.dir), filepath.FromSlash(rest)))
		}
	}
	for _, m := range mounts {
		if m.module {
			dirs = append(dirs, filepath.Join(under(top, m.dir), vendorDir, filepath.FromSlash(imported)))
		}
	}
	return dirs
}

// withheldBelow says where a link on the way to the directory, or to a file of it that go builds,
// leads that the scan does not read; "" when there is no such link. A directory that cannot be
// listed holds nothing go can read.
func withheldBelow(top, dir string, ignored []string) string {
	if why := withheld(top, dir, ignored); why != "" {
		return why
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if !builtByImport(top, dir, entry.Name()) {
			continue
		}
		if why := withheld(top, filepath.Join(dir, entry.Name()), ignored); why != "" {
			return why
		}
	}
	return ""
}

// builtByImport reports whether go reads the file of an imported package's directory: by its
// extension, and not a name it ignores. A test file of a package in testdata or below a vendor
// directory is never built, since ./... takes no such package. A package whose own directory is
// named vendor is one it does take.
func builtByImport(top, dir, name string) bool {
	if !slices.Contains(builtExtensions, filepath.Ext(name)) || !compiled(name) {
		return false
	}
	if !strings.HasSuffix(name, "_test.go") {
		return true
	}
	fromTop, err := filepath.Rel(top, dir)
	if err != nil {
		return true
	}
	parts := strings.Split(filepath.ToSlash(fromTop), "/")
	return !slices.Contains(parts, "testdata") && !slices.Contains(parts[:len(parts)-1], vendorDir)
}

// withheld is withheldBelow for one path. A path that is outside the project by its own name, as
// a replace directive may write it, and one that no link changes are not judged.
func withheld(top, name string, ignored []string) string {
	absTop, topErr := filepath.Abs(top)
	absName, nameErr := filepath.Abs(name)
	if topErr != nil || nameErr != nil {
		return ""
	}
	byName, err := filepath.Rel(absTop, absName)
	if err != nil || escapes(byName) {
		return ""
	}
	realTop, topErr := filepath.EvalSymlinks(absTop)
	target, targetErr := filepath.EvalSymlinks(absName)
	if topErr != nil || targetErr != nil || target == filepath.Join(realTop, byName) {
		return ""
	}
	inside, err := filepath.Rel(realTop, target)
	switch {
	case err != nil || escapes(inside):
		return "out of the project"
	case inGitDir(filepath.ToSlash(inside)):
		return "into " + gitDir
	case gitscope.Under(filepath.ToSlash(inside), ignored):
		return "to what git ignores"
	default:
		return ""
	}
}
