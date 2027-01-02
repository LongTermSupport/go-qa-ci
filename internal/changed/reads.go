package changed

import (
	"path"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/glob"
)

// Read declares that the tests of packages read files, which the diff cannot tell.
type Read struct {
	// Files are path patterns relative to the project root.
	Files []string
	// Packages are package directories relative to the root; one ending in "/..." names every
	// package at or below it.
	Packages []string
}

// Matches reports whether a pattern of the declaration names the file.
func (r Read) Matches(file string) bool {
	return slices.ContainsFunc(r.Files, func(pattern string) bool {
		ok, err := glob.Match(pattern, file)
		return err == nil && ok
	})
}

// MatchesTree reports whether a pattern of the declaration names every file below dir.
func (r Read) MatchesTree(dir string) bool {
	return slices.ContainsFunc(r.Files, func(pattern string) bool {
		if pattern != "**" && !strings.HasSuffix(pattern, "/**") {
			return false
		}
		ok, err := glob.Match(pattern, dir)
		return err == nil && ok
	})
}

// Names reports whether the declaration covers the package in the root-relative directory dir.
func (r Read) Names(dir string) bool {
	return slices.ContainsFunc(r.Packages, func(entry string) bool { return NamesDir(entry, dir) })
}

// NamesDir reports whether a packages entry names the package directory dir.
func NamesDir(entry, dir string) bool {
	tree, wild := strings.CutSuffix(entry, "/...")
	tree = strings.TrimPrefix(tree, "./")
	if tree == "" || path.Clean(tree) != tree {
		return false
	}
	return dir == tree || (wild && within(dir, tree))
}
