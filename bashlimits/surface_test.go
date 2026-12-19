package bashlimits_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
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
	if got := exportedNames(t); !slices.Equal(got, want) {
		t.Errorf("exported names changed:\n got %v\nwant %v", got, want)
	}
}
