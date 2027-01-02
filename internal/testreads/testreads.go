// Package testreads finds the tests that read a file outside their package with nothing declaring
// it, which run --changed therefore does not run when only that file changes.
package testreads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/launch"
	"github.com/LongTermSupport/go-qa-ci/internal/relpath"
	"github.com/LongTermSupport/go-qa-ci/internal/stage"
)

// Options says what to check.
type Options struct {
	// Root is the project root.
	Root string
	// Modules lists the module directories, relative to Root; "" is the root module.
	Modules []string
	// Reads are the declared reads.
	Reads []changed.Read
	// ConfigFile is the configuration's path relative to Root, named in the findings.
	ConfigFile string
}

// Result is the findings of a check.
type Result struct {
	// Undeclared are the reads of a file outside the package that no declaration covers.
	Undeclared []finding.Finding
	// Stale are the declarations that name no file or no package.
	Stale []finding.Finding
}

type listed struct {
	ImportPath      string
	Dir             string
	TestGoFiles     []string
	XTestGoFiles    []string
	Imports         []string
	TestImports     []string
	XTestImports    []string
	EmbedFiles      []string
	TestEmbedFiles  []string
	XTestEmbedFiles []string
}

// pkg is a package of the workspace with its root-relative directory.
type pkg struct {
	listed
	rel string
}

// tree is the files of the project, root-relative, and every directory holding one.
type tree struct {
	files map[string]bool
	dirs  map[string]bool
}

// Check reads the test files of every package. It sees a path written out, "../x" or
// filepath.Join("..", "x"), or built on a base the package gives a constant value, and resolves it
// from the package's directory, where go test runs the tests. A base found at run time is reported
// for the package to declare what it reads.
func Check(ctx context.Context, opts Options) (Result, error) {
	project, err := listFiles(opts.Root)
	if err != nil {
		return Result{}, err
	}
	var packages []pkg
	for _, module := range opts.Modules {
		found, listErr := listPackages(ctx, opts.Root, module)
		if listErr != nil {
			return Result{}, listErr
		}
		packages = append(packages, found...)
	}
	index := indexOf(packages)
	var result Result
	for _, p := range packages {
		found, checkErr := undeclared(opts, project, index, p)
		if checkErr != nil {
			return Result{}, checkErr
		}
		result.Undeclared = append(result.Undeclared, found...)
	}
	result.Stale = stale(opts, project, packages)
	return result, nil
}

// workspace is what the packages say about which of them a changed file selects.
type workspace struct {
	// dirOf is each package's directory by import path.
	dirOf map[string]string
	// isPackage holds every package directory.
	isPackage map[string]bool
	// embeddedBy is the directory of the package embedding a file.
	embeddedBy map[string]string
}

func indexOf(packages []pkg) workspace {
	index := workspace{dirOf: map[string]string{}, isPackage: map[string]bool{}, embeddedBy: map[string]string{}}
	for _, p := range packages {
		index.dirOf[p.ImportPath] = p.rel
		index.isPackage[p.rel] = true
		for _, name := range slices.Concat(p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles) {
			index.embeddedBy[path.Join(p.rel, filepath.ToSlash(name))] = p.rel
		}
	}
	return index
}

// parsed is a test file of a package.
type parsed struct {
	name string
	file *ast.File
}

// undeclared is one finding for each file or directory the package's tests name outside it, and
// one for the package if they build a path on a base that cannot be followed.
func undeclared(opts Options, project tree, index workspace, p pkg) ([]finding.Finding, error) {
	// The packages a change of which runs this one: itself and those it imports.
	selected := map[string]bool{p.rel: true}
	for _, imported := range slices.Concat(p.Imports, p.TestImports, p.XTestImports) {
		if dir, ok := index.dirOf[imported]; ok {
			selected[dir] = true
		}
	}
	set := token.NewFileSet()
	files, scopes, err := parseTests(set, p)
	if err != nil {
		return nil, err
	}
	// A declaration naming the package answers for a base that cannot be followed.
	answered := slices.ContainsFunc(opts.Reads, func(read changed.Read) bool { return read.Names(p.rel) })
	seen := map[string]bool{}
	var found []finding.Finding
	for _, f := range files {
		report := func(pos token.Pos, message string) {
			found = append(found, finding.Finding{Rule: builtin.TestReadsUndeclared, Path: path.Join(p.rel, f.name), Line: set.Position(pos).Line, Message: message})
		}
		onBases := based(scopes[f.file.Name.Name], f.file)
		if unfollowed := onBases.unfollowed; unfollowed != nil && !answered {
			answered = true
			report(unfollowed.pos, fmt.Sprintf("the tests of this package build a path on a base this check cannot follow (%s), so what they read is not known and run --changed may not run them; declare what they read in %s: [[test.reads]] files = [...] packages = [%q] (files = [\"**\"] runs them on any change)",
				unfollowed.source, opts.ConfigFile, p.rel))
		}
		for _, written := range slices.Concat(constantPaths(f.file), onBases.paths) {
			target := path.Join(p.rel, written.path)
			isFile, isDir := project.files[target], project.dirs[target]
			if seen[target] || (!isFile && !isDir) || selectedAnyway(index, p.rel, target, isDir, selected) || covered(opts.Reads, target, isDir, p.rel) {
				continue
			}
			seen[target] = true
			// The declaration takes patterns, so a name holding wildcard characters is escaped.
			pattern := escapeGlob.Replace(target)
			if isDir {
				pattern += "/**"
			}
			report(written.pos, fmt.Sprintf("this test reads %s, outside its package, so run --changed does not run it when only that changes; declare it in %s: [[test.reads]] files = [%q] packages = [%q]",
				target, opts.ConfigFile, pattern, p.rel))
		}
	}
	return found, nil
}

// parsed is a test file of a package.
type parsed struct {
	name string
	file *ast.File
}

// parseTests reads the package's test files, and what the names of each package name among them
// hold.
func parseTests(set *token.FileSet, p pkg) ([]parsed, map[string]*scope, error) {
	var files []parsed
	byPackage := map[string][]*ast.File{}
	for _, name := range slices.Concat(p.TestGoFiles, p.XTestGoFiles) {
		file, err := parser.ParseFile(set, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, nil, fmt.Errorf("parsing %s: %w", path.Join(p.rel, name), err)
		}
		files = append(files, parsed{name: name, file: file})
		byPackage[file.Name.Name] = append(byPackage[file.Name.Name], file)
	}
	scopes := map[string]*scope{}
	for _, f := range files {
		name := f.file.Name.Name
		if scopes[name] == nil {
			scopes[name] = packageScope(byPackage[name])
		}
	}
	return files, scopes, nil
}

// escapeGlob escapes the characters a path pattern reads as wildcards.
var escapeGlob = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)

// selectedAnyway reports whether target needs no declaration: a change of it runs the package in
// dir anyway, or it is a directory the package lies in. It follows the order selection does: a file
// that widens the run, Go source, an embedded file, testdata, a file go builds from its directory.
func selectedAnyway(index workspace, dir, target string, isDir bool, selected map[string]bool) bool {
	isPackage := func(at string) bool { return index.isPackage[at] }
	if within(target, dir) {
		// A directory at or above the package, which is a base for paths.
		return true
	}
	if changed.Widens(target) {
		return true
	}
	if isDir {
		// A directory of testdata: any file of it selects the testdata's owner.
		owner, ok := changed.TestdataOwner(path.Join(target, "file"), isPackage)
		return ok && owner == dir
	}
	if path.Ext(target) == ".go" {
		return selected[path.Dir(target)]
	}
	if embedder, ok := index.embeddedBy[target]; ok {
		return selected[embedder]
	}
	if owner, ok := changed.TestdataOwner(target, isPackage); ok {
		// Testdata runs its owner's tests and no importer's.
		return owner == dir
	}
	return changed.Built(target) && selected[path.Dir(target)]
}

// within reports whether name is dir or lies below it; "." holds everything.
func within(dir, name string) bool {
	return dir == "." || name == dir || strings.HasPrefix(name, dir+"/")
}

func covered(reads []changed.Read, target string, isDir bool, dir string) bool {
	return slices.ContainsFunc(reads, func(read changed.Read) bool {
		if !read.Names(dir) {
			return false
		}
		if isDir {
			return read.MatchesTree(target)
		}
		return read.Matches(target)
	})
}

type writtenPath struct {
	path string
	pos  token.Pos
}

// constantPaths is every relative path the file writes out that climbs out of its directory: a
// string starting "../", and the leading constant arguments of a Join starting "..".
func constantPaths(file *ast.File) []writtenPath {
	var found []writtenPath
	add := func(value string, pos token.Pos) {
		clean := path.Clean(value)
		if clean == ".." || strings.HasPrefix(clean, "../") {
			found = append(found, writtenPath{path: clean, pos: pos})
		}
	}
	var visit func(node ast.Node) bool
	visit = func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BasicLit:
			if value, ok := stringOf(n); ok && (strings.HasPrefix(value, "../") || strings.HasPrefix(value, "./../")) {
				add(value, n.Pos())
			}
		case *ast.CallExpr:
			parts := leadingStrings(n)
			if len(parts) > 0 && (parts[0] == ".." || strings.HasPrefix(parts[0], "../")) {
				add(path.Join(parts...), n.Pos())
				// The arguments after the constant ones may hold paths of their own.
				for _, arg := range n.Args[len(parts):] {
					ast.Inspect(arg, visit)
				}
				return false
			}
		}
		return true
	}
	ast.Inspect(file, visit)
	return found
}

// leadingStrings is the constant string arguments a call to Join starts with.
func leadingStrings(call *ast.CallExpr) []string {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "Join" {
		return nil
	}
	var parts []string
	for _, arg := range call.Args {
		literal, isLiteral := arg.(*ast.BasicLit)
		if !isLiteral {
			break
		}
		value, isString := stringOf(literal)
		if !isString {
			break
		}
		parts = append(parts, value)
	}
	return parts
}

func stringOf(literal *ast.BasicLit) (string, bool) {
	if literal.Kind != token.STRING {
		return "", false
	}
	value, err := strconv.Unquote(literal.Value)
	return value, err == nil
}

// stale is every declared pattern that matches no file and every packages entry that names none.
func stale(opts Options, project tree, packages []pkg) []finding.Finding {
	var found []finding.Finding
	report := func(format string, args ...any) {
		found = append(found, finding.Finding{Rule: builtin.TestReadsStale, Path: opts.ConfigFile, Message: fmt.Sprintf(format, args...)})
	}
	files := slices.Sorted(maps.Keys(project.files))
	for _, read := range opts.Reads {
		for _, pattern := range read.Files {
			one := changed.Read{Files: []string{pattern}}
			if !slices.ContainsFunc(files, one.Matches) {
				report("test.reads files entry %q matches no file of the project", pattern)
			}
		}
		for _, entry := range read.Packages {
			if !slices.ContainsFunc(packages, func(p pkg) bool { return changed.NamesDir(entry, p.rel) }) {
				report("test.reads packages entry %q names no package", entry)
			}
		}
	}
	return found
}

// listFiles is the project's files and the directories holding them.
func listFiles(root string) (tree, error) {
	names, err := stage.ProjectFiles(root)
	if err != nil {
		return tree{}, fmt.Errorf("listing the project's files: %w", err)
	}
	found := tree{files: map[string]bool{}, dirs: map[string]bool{}}
	for _, name := range names {
		found.files[name] = true
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			found.dirs[dir] = true
		}
	}
	return found, nil
}

func listPackages(ctx context.Context, root, module string) ([]pkg, error) {
	dir := filepath.Join(root, filepath.FromSlash(module))
	out, err := output(ctx, dir, "go", "list", "-json=ImportPath,Dir,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports,EmbedFiles,TestEmbedFiles,XTestEmbedFiles", "./...")
	if err != nil {
		return nil, err
	}
	var found []pkg
	decoder := json.NewDecoder(bytes.NewReader(out))
	for {
		var entry listed
		err := decoder.Decode(&entry)
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading go list output: %w", err)
		}
		rel, ok := relpath.Within(dir, entry.Dir)
		if !ok {
			return nil, fmt.Errorf("go list reported %s outside its module", entry.Dir)
		}
		found = append(found, pkg{listed: entry, rel: path.Join(module, rel)})
	}
}

func output(ctx context.Context, dir, program string, args ...string) ([]byte, error) {
	cmd, err := launch.Command(ctx, program, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", program, err)
	}
	var stderr bytes.Buffer
	cmd.Dir = dir
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s in %s: %w: %s", program, dir, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
