package bashlimits_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

// The exported names of this package are the supported surface: adding one is a decision, so it is
// listed here. Everything else lives in the internal measurer.
func TestExportedSurface(t *testing.T) {
	want := []string{
		"Exemption", "Finding", "Git", "KindAdded", "KindBreach", "KindDropped", "KindGrew", "KindMasked",
		"KindMeasure", "KindOrphan", "KindRaised", "KindStale", "KindTighten", "KindUnshipped", "KindWithin",
		"MaskedRuleID", "MaxCodeLines", "MaxFuncs", "MaxStmts", "MeasurerVersion", "Mode", "ModeCheck",
		"ModeRemeasure", "ModeSeed", "ModeUpdate", "OSGit", "Options", "Policy", "RefusedError", "Result",
		"Run", "SeedRefusedError",
	}
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi fs.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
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
}
