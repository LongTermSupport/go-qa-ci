package changed

import (
	"path"
	"slices"
	"strings"
)

// wideningNames are the files whose change can alter the result for every package: module and
// workspace definitions, the tool lock and the golangci configuration.
var wideningNames = []string{
	"go.mod", "go.sum", "go.work", "go.work.sum", "tools.lock",
	".golangci.yml", ".golangci.yaml", ".golangci.toml", ".golangci.json",
}

// widens reports whether a change to file calls for a run over the whole project: it is a
// widening name, one of the extra files, or inside one of the extra directories. Which files and
// directories those are is the project's configuration, never assumed here.
func widens(file string, extraFiles, extraDirs []string) bool {
	return slices.Contains(wideningNames, path.Base(file)) ||
		slices.Contains(extraFiles, file) ||
		slices.ContainsFunc(extraDirs, func(dir string) bool { return within(file, dir) })
}

// Widens reports whether a change to a file of this name always runs the whole project.
func Widens(file string) bool { return widens(file, nil, nil) }

// Built reports whether go builds a file of this name, Go source aside, into the package of its
// directory.
func Built(file string) bool { return slices.Contains(builtExtensions, path.Ext(file)) }

// TestdataOwner is the directory of the package whose tests a change of file runs because file lies
// under testdata: the nearest one at or above the directory holding that testdata.
func TestdataOwner(file string, isPackage func(dir string) bool) (string, bool) {
	dir := path.Dir(file)
	for {
		parent, last := path.Split(dir)
		parent = path.Clean(parent)
		if last == "testdata" {
			for owner := parent; ; owner = path.Dir(owner) {
				if isPackage(owner) {
					return owner, true
				}
				if owner == "." || owner == "/" {
					return "", false
				}
			}
		}
		if parent == dir || dir == "." {
			return "", false
		}
		dir = parent
	}
}

// within reports whether file lies inside dir; "." and "" are the whole project.
func within(file, dir string) bool {
	dir = path.Clean(dir)
	return dir == "." || strings.HasPrefix(file, dir+"/")
}

// ignoredByGo reports whether the go command never builds file as part of a package: it lies under
// testdata, below vendor, or under a directory whose name starts with "_" or ".". A directory named
// vendor that holds the file itself is a package like any other.
func ignoredByGo(file string) bool {
	parts := strings.Split(path.Dir(file), "/")
	for i, part := range parts {
		if part == "testdata" || (part == "vendor" && i < len(parts)-1) || strings.HasPrefix(part, "_") || (strings.HasPrefix(part, ".") && part != ".") {
			return true
		}
	}
	return false
}

// builtExtensions are the files other than Go source that go builds into the package of their
// directory.
var builtExtensions = []string{
	".s", ".S", ".sx", ".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx",
	".m", ".f", ".F", ".for", ".f90", ".syso", ".swig", ".swigcxx",
}
