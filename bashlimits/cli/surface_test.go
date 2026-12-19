package cli_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/bashlimits/cli"
)

// exportedNames returns the exported top-level names the non-test Go files of the current
// directory declare: functions (not methods), types, constants and variables.
func exportedNames(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var got []string
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			got = append(got, declNames(d)...)
		}
	}
	slices.Sort(got)
	return got
}

// declNames returns the exported names one declaration introduces.
func declNames(d ast.Decl) []string {
	var out []string
	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil && d.Name.IsExported() {
			out = append(out, d.Name.Name)
		}
	case *ast.GenDecl:
		for _, s := range d.Specs {
			switch s := s.(type) {
			case *ast.TypeSpec:
				if s.Name.IsExported() {
					out = append(out, s.Name.Name)
				}
			case *ast.ValueSpec:
				for _, n := range s.Names {
					if n.IsExported() {
						out = append(out, n.Name)
					}
				}
			}
		}
	}
	return out
}

// The exported names of this package are the supported surface: adding one is a decision.
func TestExportedSurface(t *testing.T) {
	want := []string{"App", "DefaultAllowlist", "DefaultProgram", "ExitCannotRun", "ExitFailure", "ExitOK", "ExitUsage"}
	if got := exportedNames(t); !slices.Equal(got, want) {
		t.Errorf("exported names changed:\n got %v\nwant %v", got, want)
	}
}

// The exported fields and methods of App are the surface too.
func TestAppMembers(t *testing.T) {
	var members []string
	for f := range reflect.TypeOf(cli.App{}).Fields() {
		if f.IsExported() {
			members = append(members, "field "+f.Name)
		}
	}
	for m := range reflect.TypeFor[*cli.App]().Methods() {
		members = append(members, "method "+m.Name)
	}
	slices.Sort(members)
	wantMembers := []string{"field DefaultAllowlist", "field Err", "field Git", "field Out", "field Policy", "field Program", "method Run"}
	if !slices.Equal(members, wantMembers) {
		t.Errorf("App members changed:\n got %v\nwant %v", members, wantMembers)
	}
}
