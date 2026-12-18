package bashlimits_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/bashlimits"
)

// The exported fields and methods of the exported types are the surface too, and several types here
// are aliases of internal ones: a new field or method on one must be a decision, so they are pinned.
func TestExportedMembers(t *testing.T) {
	members := func(v any) []string {
		rt := reflect.TypeOf(v)
		var out []string
		if rt.Kind() == reflect.Struct {
			for f := range rt.Fields() {
				if f.IsExported() {
					out = append(out, "field "+f.Name)
				}
			}
		}
		for m := range reflect.PointerTo(rt).Methods() {
			out = append(out, "method "+m.Name)
		}
		slices.Sort(out)
		return out
	}
	for name, c := range map[string]struct {
		v    any
		want []string
	}{
		"Finding":          {bashlimits.Finding{}, []string{"field Kind", "field Msg", "field Path"}},
		"Exemption":        {bashlimits.Exemption{}, []string{"field Pattern", "field Reason", "field Tests", "field Unjudged"}},
		"Result":           {bashlimits.Result{}, []string{"field Findings", "field Notes", "field SeedCount", "field SeedPath", "field Seeded", "field Verdict"}},
		"Options":          {bashlimits.Options{}, []string{"field Allowlist", "field Base", "field Dir", "field Policy", "field Program", "field Root", "field SeedBaseline"}},
		"Policy":           {bashlimits.Policy{}, []string{"field DaemonOwned", "field Exemptions", "method ExemptionFor", "method IsDaemonOwned", "method IsTestCode", "method Validate"}},
		"OSGit":            {bashlimits.OSGit{}, []string{"method Run"}},
		"RefusedError":     {bashlimits.RefusedError{}, []string{"field Args", "field Code", "field Stderr", "method Error"}},
		"SeedRefusedError": {bashlimits.SeedRefusedError{}, []string{"field Allowlist", "method Error"}},
	} {
		if got := members(c.v); !slices.Equal(got, c.want) {
			t.Errorf("%s members changed:\n got %v\nwant %v", name, got, c.want)
		}
	}
}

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
