package testreads

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"path/filepath"
	"slices"
	"strconv"
)

// loader reads the module's packages, each once, for what their names hold.
type loader struct {
	set      *token.FileSet
	byImport map[string]pkg
	// units holds a nil entry while a package is being read, which ends a cycle.
	units map[string]*unit
}

// parsed is a test file of a package.
type parsed struct {
	name string
	file *ast.File
}

// tests reads the package's test files, and what the names of each package name among them hold.
// Those of the package itself also see its other files.
func (l *loader) tests(p pkg) ([]parsed, map[string]*scope, error) {
	own, err := l.parse(p, slices.Concat(p.GoFiles, p.CgoFiles))
	if err != nil {
		return nil, nil, err
	}
	tests, err := l.parse(p, slices.Concat(p.TestGoFiles, p.XTestGoFiles))
	if err != nil {
		return nil, nil, err
	}
	var files []parsed
	byPackage := map[string][]*ast.File{}
	for _, file := range own {
		byPackage[file.file.Name.Name] = append(byPackage[file.file.Name.Name], file.file)
	}
	for _, file := range tests {
		files = append(files, file)
		byPackage[file.file.Name.Name] = append(byPackage[file.file.Name.Name], file.file)
	}
	scopes := map[string]*scope{}
	for _, file := range files {
		name := file.file.Name.Name
		if scopes[name] != nil {
			continue
		}
		imports, err := l.imports(byPackage[name])
		if err != nil {
			return nil, nil, err
		}
		scopes[name] = newUnit(byPackage[name], imports).top
	}
	return files, scopes, nil
}

func (l *loader) parse(p pkg, names []string) ([]parsed, error) {
	var files []parsed
	for _, name := range names {
		file, err := parser.ParseFile(l.set, filepath.Join(p.Dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path.Join(p.rel, name), err)
		}
		files = append(files, parsed{name: name, file: file})
	}
	return files, nil
}

// imports is the module's packages the files import, by the name the files use.
func (l *loader) imports(files []*ast.File) (map[string]*unit, error) {
	found := map[string]*unit{}
	for _, file := range files {
		for _, spec := range file.Imports {
			importPath, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return nil, fmt.Errorf("reading an import of %s: %w", file.Name.Name, err)
			}
			imported, ok, err := l.unit(importPath)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			name := imported.name
			if spec.Name != nil {
				name = spec.Name.Name
			}
			found[name] = imported
		}
	}
	return found, nil
}

// unit reads the files other than tests of a package of the module. It gives none for any other
// package, and for one still being read.
func (l *loader) unit(importPath string) (*unit, bool, error) {
	if known, ok := l.units[importPath]; ok {
		return known, known != nil, nil
	}
	p, ok := l.byImport[importPath]
	if !ok {
		return nil, false, nil
	}
	l.units[importPath] = nil
	own, err := l.parse(p, slices.Concat(p.GoFiles, p.CgoFiles))
	if err != nil {
		return nil, false, err
	}
	files := make([]*ast.File, len(own))
	for i, file := range own {
		files[i] = file.file
	}
	imports, err := l.imports(files)
	if err != nil {
		return nil, false, err
	}
	l.units[importPath] = newUnit(files, imports)
	return l.units[importPath], true, nil
}
