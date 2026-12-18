package cli_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/bashlimits/cli"
)

// The exported names of this package are the supported surface: adding one is a decision.
func TestExportedSurface(t *testing.T) {
	want := []string{"App", "DefaultAllowlist", "DefaultProgram", "ExitCannotRun", "ExitFailure", "ExitOK", "ExitUsage"}
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					if d.Recv == nil && d.Name.IsExported() {
						got = append(got, d.Name.Name)
					}
				case *ast.GenDecl:
					for _, s := range d.Specs {
						switch s := s.(type) {
						case *ast.TypeSpec:
							if s.Name.IsExported() {
								got = append(got, s.Name.Name)
							}
						case *ast.ValueSpec:
							for _, n := range s.Names {
								if n.IsExported() {
									got = append(got, n.Name)
								}
							}
						}
					}
				}
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("exported names changed:\n got %v\nwant %v", got, want)
	}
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
