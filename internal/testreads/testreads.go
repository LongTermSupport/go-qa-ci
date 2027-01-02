// Package testreads finds the tests that read a file outside their package with nothing declaring
// it, which run --changed therefore does not run when only that file changes.
package testreads

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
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
	// HandKept are the packages a declaration alone answers for.
	HandKept []HandKept
}

// Note is the line that says the package rests on a list kept by hand.
func (h HandKept) Note() string {
	files := make([]string, len(h.Files))
	for i, file := range h.Files {
		files[i] = strconv.Quote(file)
	}
	return fmt.Sprintf("note[testreads]: %s: %s is answered by a hand-kept declaration only, which this check cannot tell is complete: files = [%s]\n",
		h.Package, h.Source, strings.Join(files, ", "))
}

// HandKept is a package whose tests build a path on a base found at run time, or read a tree
// above their package, which a declaration answers for: a list kept by hand, which this check
// cannot tell is complete.
type HandKept struct {
	// Package is the package's directory from the root.
	Package string
	// Source is what the declaration answers for.
	Source string
	// Files are the patterns declared for the package.
	Files []string
}

type listed struct {
	ImportPath      string
	Dir             string
	GoFiles         []string
	CgoFiles        []string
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
	// published are the directories holding something git would publish, a link included; nil
	// outside git, where nothing is ignored.
	published map[string]bool
	// links are the symbolic links git would publish, which a declaration may match like a
	// file.
	links []string
}

// publishes reports whether the repository holds the directory's name, or would.
func (t tree) publishes(dir string) bool {
	return dir == "." || t.published == nil || t.published[dir]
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
	project.published, project.links, err = publishedIn(ctx, opts.Root)
	if err != nil {
		return Result{}, err
	}
	var result Result
	for _, p := range packages {
		found, kept, checkErr := undeclared(opts, project, index, p)
		if checkErr != nil {
			return Result{}, checkErr
		}
		result.Undeclared = append(result.Undeclared, found...)
		// go list also reports packages git ignores, whose names the repository need not hold.
		if project.publishes(p.rel) {
			result.HandKept = append(result.HandKept, kept...)
		}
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
	// names reads the packages for what their names hold.
	names *loader
	// embeddedBy is the directory of the package embedding a file.
	embeddedBy map[string]string
}

func indexOf(packages []pkg) workspace {
	index := workspace{
		dirOf: map[string]string{}, isPackage: map[string]bool{}, embeddedBy: map[string]string{},
		names: &loader{set: token.NewFileSet(), byImport: map[string]pkg{}, units: map[string]*unit{}},
	}
	for _, p := range packages {
		index.dirOf[p.ImportPath] = p.rel
		index.isPackage[p.rel] = true
		index.names.byImport[p.ImportPath] = p
		for _, name := range slices.Concat(p.EmbedFiles, p.TestEmbedFiles, p.XTestEmbedFiles) {
			index.embeddedBy[path.Join(p.rel, filepath.ToSlash(name))] = p.rel
		}
	}
	return index
}

// undeclared is one finding for each file or directory the package's tests name outside it, and
// one for the package if they build a path on a base that cannot be followed. A package whose
// declaration answers for such a base is returned as hand-kept instead.
func undeclared(opts Options, project tree, index workspace, p pkg) ([]finding.Finding, []HandKept, error) {
	// The packages a change of which runs this one: itself and those it imports.
	selected := map[string]bool{p.rel: true}
	for _, imported := range slices.Concat(p.Imports, p.TestImports, p.XTestImports) {
		if dir, ok := index.dirOf[imported]; ok {
			selected[dir] = true
		}
	}
	set := index.names.set
	files, scopes, err := index.names.tests(p)
	if err != nil {
		return nil, nil, err
	}
	// A declaration naming the package answers for a base that cannot be followed, and for a
	// tree read above the package.
	answered := slices.ContainsFunc(opts.Reads, func(read changed.Read) bool { return read.Names(p.rel) })
	seen := map[string]bool{}
	var found []finding.Finding
	trees := &openedTrees{opts: opts, dir: p.rel, declared: answered, ignored: !project.publishes(p.rel), seen: map[string]bool{}}
	var unfollowed *writtenBase
	for _, f := range files {
		report := func(pos token.Pos, message string) {
			found = append(found, finding.Finding{Rule: builtin.TestReadsUndeclared, Path: path.Join(p.rel, f.name), Line: set.Position(pos).Line, Message: message})
		}
		onBases := based(scopes[f.file.Name.Name], f.file)
		unfollowed = cmp.Or(unfollowed, onBases.unfollowed)
		if unfollowed := onBases.unfollowed; unfollowed != nil && !answered {
			answered = true
			report(unfollowed.pos, fmt.Sprintf("the tests of this package build a path on a base this check cannot follow (%s), so what they read is not known and run --changed may not run them; declare what they read in %s: [[test.reads]] files = [...] packages = [%q] (files = [\"**\"] runs them on any change)",
				unfollowed.source, opts.ConfigFile, p.rel))
		}
		trees.report(onBases.trees, report)
		for _, written := range slices.Concat(constantPaths(f.file), onBases.paths) {
			target, link := named(opts.Root, project, path.Join(p.rel, written.path))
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
			where := missed(index, p.rel, target, isDir, selected)
			read := target
			if link != "" {
				read = target + " (which the symbolic link on " + link + " leads to)"
			}
			report(written.pos, fmt.Sprintf("this test reads %s, %s; declare it in %s: [[test.reads]] files = [%q] packages = [%q]",
				read, where, opts.ConfigFile, pattern, p.rel))
		}
	}
	return found, handKept(opts.Reads, p.rel, unfollowed, trees.answered), nil
}

// handKept is the entry for the package in dir where a declaration answers for a base that
// cannot be followed or, failing that, for a tree, and nil otherwise.
func handKept(reads []changed.Read, dir string, unfollowed *writtenBase, tree string) []HandKept {
	source := tree
	if unfollowed != nil {
		source = "a path built on " + unfollowed.source
	}
	var files []string
	for _, read := range reads {
		if !read.Names(dir) {
			continue
		}
		for _, file := range read.Files {
			if !slices.Contains(files, file) {
				files = append(files, file)
			}
		}
	}
	if source == "" || len(files) == 0 {
		return nil
	}
	return []HandKept{{Package: dir, Source: source, Files: files}}
}

// aboveThePackage is the root-relative directory a path names from the package in dir, and
// whether that is a directory of the project the package lies below.
func aboveThePackage(dir, written string) (string, bool) {
	tree := path.Join(dir, written)
	return tree, tree != dir && tree != ".." && !strings.HasPrefix(tree, "../") && within(tree, dir)
}

// named is what a written path names: the file or directory of the project there, or else the
// one the symbolic links on the way lead to, with the path as written as the link.
func named(root string, project tree, written string) (target, link string) {
	// The project's files hold no symbolic link, so a path through one is none of them.
	if project.files[written] || project.dirs[written] {
		return written, ""
	}
	led := leadsTo(root, written)
	if led == "" {
		return written, ""
	}
	return led, written
}

// leadsTo is the root-relative path the symbolic links on the way to target name; "" where there
// is none, or it lies outside the project, where no diff reaches it. A test writes literals that
// are no path at all, to be refused by what it tests, so whatever keeps one from being resolved
// means it names nothing of the project.
func leadsTo(root, target string) string {
	// An absolute link is compared with an absolute root.
	top, absErr := filepath.Abs(root)
	resolved, resolveErr := filepath.EvalSymlinks(filepath.Join(top, filepath.FromSlash(target)))
	if absErr != nil || resolveErr != nil {
		return ""
	}
	led, ok := relpath.Within(top, resolved)
	if !ok || led == target {
		return ""
	}
	return led
}

// openedTrees judges the directories the tests of the package in dir open or walk.
type openedTrees struct {
	opts Options
	dir  string
	// declared is whether a declaration names the package.
	declared bool
	// ignored is whether git would publish nothing of the package, which go list reports all the
	// same.
	// A finding would name it and ask for a declaration of a package the project lacks.
	ignored bool
	seen    map[string]bool
	// answered is the first tree only part of which the declarations cover.
	answered string
}

// report is one finding for each call and directory above the package that a package no
// declaration names reads.
func (o *openedTrees) report(trees []writtenPath, report func(token.Pos, string)) {
	for _, opened := range trees {
		tree, above := aboveThePackage(o.dir, opened.path)
		if o.ignored || !above || o.seen[opened.call+" "+tree] || covered(o.opts.Reads, tree, true, o.dir) {
			continue
		}
		if o.declared {
			o.answered = cmp.Or(o.answered, opened.call+" on a directory above its package")
			continue
		}
		o.seen[opened.call+" "+tree] = true
		pattern := "**"
		if tree != "." {
			pattern = escapeGlob.Replace(tree) + "/**"
		}
		report(opened.pos, fmt.Sprintf("this test reads every file under %s (%s on a directory above its package), so run --changed does not run it when only such a file changes; declare it in %s: [[test.reads]] files = [%q] packages = [%q]",
			tree, opened.call, o.opts.ConfigFile, pattern, o.dir))
	}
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
		// But a file another package embeds runs that package instead.
		return ok && owner == dir && !embedsElsewhere(index, target, selected)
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

// embedsElsewhere reports whether a file below target is embedded by a package a change of which
// does not run this one.
func embedsElsewhere(index workspace, target string, selected map[string]bool) bool {
	for file, embedder := range index.embeddedBy {
		if !selected[embedder] && within(target, file) {
			return true
		}
	}
	return false
}

// missed says which change of target does not run the package in dir.
func missed(index workspace, dir, target string, isDir bool, selected map[string]bool) string {
	if !within(dir, target) {
		return "outside its package, so run --changed does not run it when only that changes"
	}
	// Only in the package's testdata does a change run it but for the files embedded elsewhere.
	isPackage := func(at string) bool { return index.isPackage[at] }
	if owner, ok := changed.TestdataOwner(path.Join(target, "file"), isPackage); isDir && ok && owner == dir && embedsElsewhere(index, target, selected) {
		return "which holds a file another package embeds, so run --changed does not run this package when only that file changes"
	}
	return "and run --changed does not run the package when only that changes"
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
	// call names the call that opens or walks the path as a tree, "" for any other.
	call string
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
	files := slices.Concat(slices.Sorted(maps.Keys(project.files)), project.links)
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

// publishedIn is what git would publish under root: every directory holding something, and the
// symbolic links. Outside a git work tree the directories are nil and every link is one.
func publishedIn(ctx context.Context, root string) (map[string]bool, []string, error) {
	inside, err := gitscope.InsideWorkTree(ctx, root)
	if err != nil {
		return nil, nil, err
	}
	if !inside {
		links, walkErr := linksUnder(root)
		return nil, links, walkErr
	}
	names, err := gitscope.Files(ctx, root)
	if err != nil {
		return nil, nil, fmt.Errorf("listing what git would publish: %w", err)
	}
	dirs := map[string]bool{}
	var links []string
	for _, name := range names {
		// A repository inside this one is listed as a directory: no file of this one.
		if strings.HasSuffix(name, "/") {
			continue
		}
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			dirs[dir] = true
		}
		info, statErr := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
		switch {
		case errors.Is(statErr, fs.ErrNotExist):
			// A deleted tracked file is still listed.
		case statErr != nil:
			return nil, nil, fmt.Errorf("reading what git would publish: %w", statErr)
		case info.Mode()&fs.ModeSymlink != 0:
			links = append(links, name)
		}
	}
	return dirs, links, nil
}

// linksUnder is every symbolic link under root, outside .git.
func linksUnder(root string) ([]string, error) {
	var links []string
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case entry.IsDir() && entry.Name() == ".git":
			return filepath.SkipDir
		case entry.Type()&fs.ModeSymlink != 0:
			rel, relErr := filepath.Rel(root, name)
			if relErr != nil {
				return relErr
			}
			links = append(links, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the project's links: %w", err)
	}
	return links, nil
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
	out, err := output(ctx, dir, "go", "list", "-json=ImportPath,Dir,GoFiles,CgoFiles,TestGoFiles,XTestGoFiles,Imports,TestImports,XTestImports,EmbedFiles,TestEmbedFiles,XTestEmbedFiles", "./...")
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
