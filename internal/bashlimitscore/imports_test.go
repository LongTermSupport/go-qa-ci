package bashlimitscore_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The package is meant to be published for other repositories to import, so it may import the
// standard library and the one parser it measures bash with, and nothing else: an import of
// another package of this module would drag it (and what it imports) into every consumer, and
// any other third-party one into their go.mod. A path is the standard library's when its first
// element has no dot. Only the files of this directory are read, not a subpackage's.
func TestPackageImportsNothingFromTheRestOfTheModule(t *testing.T) {
	const bashParser = "mvdan.cc/sh/v3/"
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := dir.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	fset := token.NewFileSet()
	checked := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := dir.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, name, src, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		for _, spec := range file.Imports {
			path := strings.Trim(spec.Path.Value, `"`)
			first := path
			if slash := strings.IndexByte(path, '/'); slash >= 0 {
				first = path[:slash]
			}
			if strings.Contains(first, ".") && !strings.HasPrefix(path, bashParser) {
				t.Errorf("%s imports %s: only the standard library and %s may be imported", name, path, bashParser)
			}
		}
	}
	if checked == 0 {
		t.Fatal("no source file was checked")
	}
}
