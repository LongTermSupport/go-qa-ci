// Package suppression finds every route by which a finding can be silenced without an entry in
// the project record (TOOLING-SPEC 4.3) and turns each into a finding unless the record licenses it.
//
// The routes are: the comment directives of golangci-lint, staticcheck, gosec and ast-grep in Go
// source; a hand-written generated-code header, which makes golangci-lint and staticcheck skip
// the file; staticcheck.conf; and the exclusion and disabling settings of golangci-lint
// configuration. A file that cannot be parsed is reported, because what it silences is unknown.
// Everything is read from syntax, never from type information, so no build or tool run is needed.
package suppression

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/glob"
	"github.com/LongTermSupport/go-qa-ci/internal/root"
)

// Route says how a suppression is expressed.
type Route string

// The suppression routes.
const (
	// RouteNolint is a golangci-lint nolint directive.
	RouteNolint Route = "nolint directive"
	// RouteLintIgnore is a staticcheck line or file ignore directive.
	RouteLintIgnore Route = "staticcheck ignore directive"
	// RouteGosec is a gosec nosec marker.
	RouteGosec Route = "gosec nosec marker"
	// RouteAstGrep is an ast-grep ignore comment.
	RouteAstGrep Route = "ast-grep ignore comment"
	// RouteGeneratedHeader is a generated-code header, which exempts the file from linting.
	RouteGeneratedHeader Route = "generated-code header"
	// RouteStaticcheckConf is a setting in staticcheck.conf that silences checks.
	RouteStaticcheckConf Route = "staticcheck.conf setting"
	// RouteGolangciConfig is an exclusion or disabling setting in golangci-lint configuration.
	RouteGolangciConfig Route = "golangci-lint configuration setting"
	// RouteGolangciExclusionRule is a `linters.exclusions.rules` entry in golangci-lint
	// configuration: it hides a check in part of the code, and no record entry can license it.
	RouteGolangciExclusionRule Route = "golangci-lint exclusion rule"
	// RouteUncheckedImport is an import of a package ./... leaves out, which no gate then reads.
	RouteUncheckedImport Route = "import of a package no gate reads"
)

// Suppression is one thing that silences a defence.
type Suppression struct {
	// Rule is the identifier being silenced, as the defence prints it; empty when the directive
	// names none, which no record entry can license.
	Rule string
	// Path is the file, relative to the root and slash-separated.
	Path string
	// Route is how the suppression is expressed.
	Route Route
	// Bare says why the suppression is not acceptable even when recorded: it names no rule, or
	// gives no reason. Empty when it is acceptable.
	Bare string
	// Line is 1-based; 0 when the format has no usable line.
	Line int
}

// String renders the suppression compactly: rule@path:line, with " bare" when Bare is set.
func (s Suppression) String() string {
	rule := s.Rule
	if rule == "" {
		rule = "(none)"
	}
	text := fmt.Sprintf("%s@%s:%d", rule, s.Path, s.Line)
	if s.Bare != "" {
		text += " bare"
	}
	return text
}

// Unparseable is a file whose suppressions cannot be determined.
type Unparseable struct {
	// Path is the file, relative to the root.
	Path string
	// Message is the parser's complaint.
	Message string
	// Unread is set for a symbolic link the scan would not or could not read through.
	Unread bool
}

// Result is what a scan found.
type Result struct {
	// Suppressions are in path, then line, order.
	Suppressions []Suppression
	// Unparseable are the files that could not be read as what their name says.
	Unparseable []Unparseable
}

// Options narrow a scan.
type Options struct {
	// Scope limits the scan to these paths (files or directories) relative to the root; empty
	// means the whole project.
	Scope []string
	// Exclude lists globs, relative to the root, of files and directories not scanned.
	Exclude []string
	// Ignored lists the entries git ignores, relative to the root (a directory with a trailing
	// slash): no commit contains them, so none is scanned (gitscope.Ignored).
	Ignored []string
}

// skippedDirs are never walked: the go tool's ./... leaves out testdata, and .git holds no project
// code. node_modules is walked, since ./... takes a package there like any other.
var skippedDirs = []string{gitDir, "testdata"}

// gitDir holds a repository's own files, no part of any commit.
const gitDir = ".git"

// vendorDir holds third-party code in the directories below it, which ./... leaves out. A package
// whose own directory has this name is project code that ./... takes, so its files are read.
const vendorDir = "vendor"

// Scan walks the project at dir and returns every suppression and every unparseable file.
func Scan(dir string, opts Options) (Result, error) {
	handle, err := os.OpenRoot(dir)
	if err != nil {
		return Result{}, fmt.Errorf("scan %s: %w", dir, err)
	}
	fsys := handle.FS()
	var result Result
	var mounts []mount
	var imports []goImport
	walkErr := fs.WalkDir(fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if skipped(name, entry, opts.Exclude) || gitscope.Under(name, opts.Ignored) {
			return skipDir(entry)
		}
		if entry.IsDir() || !isModuleFile(entry.Name()) && !root.InScope(name, opts.Scope) {
			return nil
		}
		scanner, ok := scannerFor(name)
		if !ok {
			if entry.Type()&fs.ModeSymlink == 0 || !isToolRead(name) {
				return nil
			}
			scanner = readNothing
		}
		scanned, err := scanEntry(fsys, dir, name, entry, scanner, opts.Ignored)
		if err != nil {
			return err
		}
		mounts = append(mounts, scanned.mounts...)
		// A link that was not read is said wherever it is: go reads a go.mod below the root too.
		if scanned.problem != "" && (scanned.unread || reportable(name, opts.Scope)) {
			result.Unparseable = append(result.Unparseable, Unparseable{Path: name, Message: scanned.problem, Unread: scanned.unread})
		}
		result.Suppressions = append(result.Suppressions, scanned.found...)
		imports = append(imports, scanned.imports...)
		return nil
	})
	closeErr := handle.Close()
	if walkErr != nil {
		return Result{}, fmt.Errorf("scan %s: %w", dir, walkErr)
	}
	if closeErr != nil {
		return Result{}, fmt.Errorf("scan %s: %w", dir, closeErr)
	}
	ruleLinks, err := linkedRuleFiles(dir, opts.Exclude, opts.Ignored)
	if err != nil {
		return Result{}, fmt.Errorf("scan %s: %w", dir, err)
	}
	result.Unparseable = append(result.Unparseable, ruleLinks...)
	result.Suppressions = append(result.Suppressions, uncheckedImports(dir, imports, mounts)...)
	result.Unparseable = append(result.Unparseable, linkedImports(dir, imports, mounts, opts.Ignored)...)
	sortResult(&result)
	return result, nil
}

// scanEntry scans a file of the walk. What go does not read as a file yields nothing.
func scanEntry(fsys fs.FS, dir, name string, entry fs.DirEntry, scanner fileScanner, ignored []string) (fileScan, error) {
	if entry.Type()&fs.ModeSymlink != 0 {
		if goIgnoresLink(dir, name) {
			return fileScan{}, nil
		}
		return scanLink(fsys, dir, name, scanner, ignored), nil
	}
	if !entry.Type().IsRegular() {
		return fileScan{}, nil
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fileScan{}, fmt.Errorf("reading %s: %w", name, err)
	}
	return scanner(name, data), nil
}

// scanLink is scanEntry for a symbolic link, where what cannot or must not be read is a problem
// of the file and not of the scan.
func scanLink(fsys fs.FS, dir, name string, scanner fileScanner, ignored []string) fileScan {
	inside, resolved := resolvedIn(dir, name)
	// What is found in either would be quoted in the log, and no commit holds the file.
	if resolved && gitscope.Under(inside, ignored) {
		return fileScan{problem: "the symbolic link leads to a file git ignores, which is not read", unread: true}
	}
	if resolved && inGitDir(inside) {
		return fileScan{problem: "the symbolic link leads into " + gitDir + ", which is not read", unread: true}
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		// go follows the link even where this scan cannot, out of the project for one.
		return fileScan{problem: "cannot read through the symbolic link: " + err.Error(), unread: true}
	}
	scanned := scanner(name, data)
	if scanned.problem != "" {
		// The parser quotes what it read, and a link may lead to a file git ignores.
		return fileScan{problem: "what the symbolic link leads to does not parse", imports: scanned.imports}
	}
	return scanned
}

// goIgnoresLink reports whether go leaves out a link named as a file it builds: one whose name starts
// with "." or "_", or one that leads to a directory.
func goIgnoresLink(dir, name string) bool {
	if !isBuilt(name) {
		return false
	}
	if base := path.Base(name); strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
		return true
	}
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name)))
	return err == nil && info.IsDir()
}

// resolvedIn is the slash path under dir of the entry the link resolves to. A link that does not
// resolve leads to nothing that could be read.
func resolvedIn(dir, name string) (string, bool) {
	top, topErr := filepath.EvalSymlinks(dir)
	target, targetErr := filepath.EvalSymlinks(filepath.Join(dir, filepath.FromSlash(name)))
	if topErr != nil || targetErr != nil {
		return "", false
	}
	inside, err := filepath.Rel(top, target)
	return filepath.ToSlash(inside), err == nil
}

// inGitDir reports whether the path is in or is a .git. Case is ignored: where a file system
// ignores it, every spelling is that directory.
func inGitDir(name string) bool {
	return slices.ContainsFunc(strings.Split(name, "/"), func(part string) bool { return strings.EqualFold(part, gitDir) })
}

func skipDir(entry fs.DirEntry) error {
	if entry.IsDir() {
		return fs.SkipDir
	}
	return nil
}

// skipped reports whether the walk leaves name alone: a directory that holds no project code, or
// anything an exclude glob names. The root itself is never skipped.
func skipped(name string, entry fs.DirEntry, exclude []string) bool {
	if name == "." {
		return false
	}
	if entry.IsDir() && (slices.Contains(skippedDirs, entry.Name()) || path.Base(path.Dir(name)) == vendorDir) {
		return true
	}
	for _, pattern := range exclude {
		if ok, err := glob.Match(pattern, name); err == nil && ok {
			return true
		}
	}
	return false
}

// fileScan is what reading one file yields: its suppressions, or the parser's complaint when the
// file cannot be read as what its name says. An unparseable file is a result of the scan, not a
// failure of it.
type fileScan struct {
	problem string
	unread  bool
	found   []Suppression
	imports []goImport
	mounts  []mount
}

// goImport is one import of a Go file that go compiles, with the suppression it would be.
type goImport struct {
	path string
	// test is set for an import of a test file, which compiles nothing into the program.
	test bool
	as   Suppression
}

func unparseable(err error) fileScan { return fileScan{problem: err.Error()} }

// fileScanner extracts the suppressions from one file.
type fileScanner func(name string, data []byte) fileScan

// scannerFor picks the scanner for a file by its name; false means the file holds no route.
func scannerFor(name string) (fileScanner, bool) {
	base := path.Base(name)
	switch {
	case strings.HasSuffix(base, ".go"):
		return scanGo, true
	case base == moduleFile:
		return scanGoMod, true
	case base == workFile:
		return scanGoWork, true
	case base == "staticcheck.conf":
		return scanStaticcheckConf, true
	case isGolangciConfig(base):
		return scanGolangci, true
	default:
		return nil, false
	}
}

func sortResult(result *Result) {
	slices.SortStableFunc(result.Suppressions, func(a, b Suppression) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	slices.SortFunc(result.Unparseable, func(a, b Unparseable) int { return strings.Compare(a.Path, b.Path) })
}
