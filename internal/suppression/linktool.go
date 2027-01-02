package suppression

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/astgrep"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/glob"
)

// toolFiles are the files, by whole name, that hold no suppression and that go or ast-grep read.
var toolFiles = []string{"go.sum", "go.work.sum", astgrep.ConfigFile}

// isBuilt reports whether go build reads a file of this name from a package directory.
func isBuilt(name string) bool { return slices.Contains(builtExtensions, path.Ext(name)) }

// isToolRead reports whether a tool of the run reads a file of this name.
func isToolRead(name string) bool {
	return isBuilt(name) || slices.Contains(toolFiles, path.Base(name))
}

// readNothing scans a file that holds no suppression, so that a link of its name is still judged.
func readNothing(string, []byte) fileScan { return fileScan{} }

// linkedRuleFiles reports each link among the rules, rule tests and utility rules sgconfig.yml
// names through which ast-grep reads what the scan does not. They are YAML under directories only
// that file names, so the walk cannot tell them from any other. A sgconfig.yml that is itself such
// a link is not loaded, so nothing it names reaches the log; the walk reports it unless an exclude
// glob keeps the walk from it.
func linkedRuleFiles(top string, exclude, ignored []string) ([]Unparseable, error) {
	var found []Unparseable
	report := func(name, why string) {
		found = append(found, Unparseable{Path: name, Message: "ast-grep reads through a symbolic link " + why + ", which is not read", Unread: true})
	}
	if why := withheld(top, filepath.Join(top, astgrep.ConfigFile), ignored); why != "" {
		if excluded(astgrep.ConfigFile, exclude) {
			report(astgrep.ConfigFile, why)
		}
		return found, nil
	}
	project, _, loadErr := astgrep.LoadProject(top)
	var dirs []string
	// A file that does not load names no directory to ast-grep either: its step fails on it, and a
	// link of that name is judged by the walk.
	if loadErr == nil {
		dirs = slices.Concat(project.RuleDirs, project.TestDirs, project.UtilDirs)
	}
	for _, dir := range dirs {
		if err := linkedUnder(top, dir, ignored, report); err != nil {
			return nil, fmt.Errorf("rule directory %s: %w", dir, err)
		}
	}
	return found, nil
}

// linkedUnder reports the links of one directory sgconfig.yml names.
func linkedUnder(top, dir string, ignored []string, report func(name, why string)) error {
	if !fs.ValidPath(path.Clean(dir)) {
		return nil
	}
	start := filepath.Join(top, filepath.FromSlash(path.Clean(dir)))
	if why := withheld(top, start, ignored); why != "" {
		report(astgrep.ConfigFile, why)
		return nil
	}
	// The directory may be a link to one of the project, which a walk does not go into.
	resolved, err := filepath.EvalSymlinks(start)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	realTop, err := filepath.EvalSymlinks(top)
	if err != nil {
		return err
	}
	return filepath.WalkDir(resolved, func(current string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return fs.SkipDir
		}
		if err != nil {
			return err
		}
		if !ruleEntry(current, entry) {
			return nil
		}
		// Named as ast-grep names it: below the directory as sgconfig.yml writes it.
		below, relErr := filepath.Rel(resolved, current)
		if relErr != nil {
			return fmt.Errorf("naming %s: %w", current, relErr)
		}
		name := path.Join(path.Clean(dir), filepath.ToSlash(below))
		// git lists what it ignores by the real name, which differs under a linked directory.
		actual, relErr := filepath.Rel(realTop, current)
		if relErr != nil {
			return fmt.Errorf("naming %s: %w", current, relErr)
		}
		if gitscope.Under(name, ignored) || gitscope.Under(filepath.ToSlash(actual), ignored) {
			return nil
		}
		if why := withheld(top, filepath.Join(top, filepath.FromSlash(name)), ignored); why != "" {
			report(name, why)
		}
		return nil
	})
}

// excluded reports whether an exclude glob names the file.
func excluded(name string, patterns []string) bool {
	return slices.ContainsFunc(patterns, func(pattern string) bool {
		ok, err := glob.Match(pattern, name)
		return err == nil && ok
	})
}

// ruleEntry reports whether ast-grep may read through the entry: a YAML file, or a link to a
// directory.
func ruleEntry(name string, entry fs.DirEntry) bool {
	if entry.IsDir() {
		return false
	}
	if strings.HasSuffix(name, ".yml") || strings.HasSuffix(name, ".yaml") {
		return true
	}
	if entry.Type()&fs.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(name)
	return err == nil && info.IsDir()
}
