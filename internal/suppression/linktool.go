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
// that file names, so the walk cannot tell them from any other.
func linkedRuleFiles(top string, ignored []string) ([]Unparseable, error) {
	project, _, loadErr := astgrep.LoadProject(top)
	var dirs []string
	// A file that does not load names no directory to ast-grep either: its step fails on it, and a
	// link of that name is judged by the walk.
	if loadErr == nil {
		dirs = slices.Concat(project.RuleDirs, project.TestDirs, project.UtilDirs)
	}
	var found []Unparseable
	report := func(name, why string) {
		found = append(found, Unparseable{Path: name, Message: "ast-grep reads through a symbolic link " + why + ", which is not read", Unread: true})
	}
	for _, dir := range dirs {
		if !fs.ValidPath(path.Clean(dir)) {
			continue
		}
		start := filepath.Join(top, filepath.FromSlash(path.Clean(dir)))
		if why := withheld(top, start, ignored); why != "" {
			report(astgrep.ConfigFile, why)
			continue
		}
		err := filepath.WalkDir(start, func(current string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return fs.SkipDir
			}
			if err != nil {
				return err
			}
			if !ruleEntry(current, entry) {
				return nil
			}
			if why := withheld(top, current, ignored); why != "" {
				name, relErr := filepath.Rel(top, current)
				if relErr != nil {
					return fmt.Errorf("naming %s: %w", current, relErr)
				}
				report(filepath.ToSlash(name), why)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("rule directory %s: %w", dir, err)
		}
	}
	return found, nil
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
