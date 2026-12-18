package bashlimits_test

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/bashlimits"
)

// Environment of the golden comparison. With BASHLIMITS_GOLDEN_ROOT unset the test is skipped.
//
//	BASHLIMITS_GOLDEN_ROOT       a repository checkout (with its history) to judge, read-only
//	BASHLIMITS_GOLDEN_ALLOWLIST  the repository's allowlist path, relative to the root
//	BASHLIMITS_GOLDEN_POLICY     the repository's own bashlimits directory, relative to the root,
//	                             holding exempt.go and daemonowned.go with its Exemptions and
//	                             DaemonOwnedFiles tables
//
// A repository that keeps its own copy judges its tree green with it. This test judges the same
// tree with this package and the same exemptions: any finding is a difference between the two to
// decide before the repository drops its copy.
func TestGoldenTreeJudgesAConsumersTreeAsItsOwnCopyDoes(t *testing.T) {
	root := os.Getenv("BASHLIMITS_GOLDEN_ROOT")
	if root == "" {
		t.Skip("BASHLIMITS_GOLDEN_ROOT is not set")
	}
	allowlist := os.Getenv("BASHLIMITS_GOLDEN_ALLOWLIST")
	policyDir := os.Getenv("BASHLIMITS_GOLDEN_POLICY")
	if allowlist == "" || policyDir == "" {
		t.Fatal("BASHLIMITS_GOLDEN_ALLOWLIST and BASHLIMITS_GOLDEN_POLICY must be set with BASHLIMITS_GOLDEN_ROOT")
	}
	exempt := readExemptionTable(t, filepath.Join(root, policyDir, "exempt.go"), "Exemptions")
	owned := readExemptionTable(t, filepath.Join(root, policyDir, "daemonowned.go"), "DaemonOwnedFiles")
	t.Logf("policy: %d exemptions, %d daemon-owned files", len(exempt), len(owned))
	res, err := bashlimits.Run(context.Background(), bashlimits.OSGit{}, bashlimits.Options{
		Root:      root,
		Allowlist: allowlist,
		Policy:    bashlimits.Policy{Exemptions: exempt, DaemonOwned: owned},
	}, bashlimits.ModeCheck)
	if err != nil {
		t.Fatalf("no verdict: %v", err)
	}
	for _, f := range res.Findings {
		t.Errorf("finding: %+v", f)
	}
	t.Logf("verdict: %s (%d notes)", res.Verdict, len(res.Notes))
}

// readExemptionTable reads the composite literal assigned to the package variable name in the
// Go file at path: a []Exemption whose entries are positional (Pattern, Reason, Tests, Unjudged)
// or keyed, with string literals, constants of the same file, and true or false.
func readExemptionTable(t *testing.T, path, name string) []bashlimits.Exemption {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}
	consts := map[string]ast.Expr{}
	var table *ast.CompositeLit
	for _, decl := range file.Decls {
		gen, isGen := decl.(*ast.GenDecl)
		if !isGen {
			continue
		}
		for _, spec := range gen.Specs {
			value, isValue := spec.(*ast.ValueSpec)
			if !isValue {
				continue
			}
			for i, ident := range value.Names {
				if i >= len(value.Values) {
					continue
				}
				if gen.Tok == token.CONST {
					consts[ident.Name] = value.Values[i]
				}
				if ident.Name == name {
					table, _ = value.Values[i].(*ast.CompositeLit)
				}
			}
		}
	}
	if table == nil {
		t.Fatalf("%s holds no composite literal named %s", path, name)
	}
	var out []bashlimits.Exemption
	for _, elt := range table.Elts {
		entry, isLit := elt.(*ast.CompositeLit)
		if !isLit {
			t.Fatalf("%s: an entry of %s is not a composite literal", path, name)
		}
		var e bashlimits.Exemption
		for i, field := range entry.Elts {
			key, value := "", field
			if kv, keyed := field.(*ast.KeyValueExpr); keyed {
				key, value = kv.Key.(*ast.Ident).Name, kv.Value
			} else {
				key = []string{"Pattern", "Reason", "Tests", "Unjudged"}[i]
			}
			switch key {
			case "Pattern":
				e.Pattern = evalString(t, value, consts)
			case "Reason":
				e.Reason = evalString(t, value, consts)
			case "Tests":
				e.Tests = evalBool(t, value)
			case "Unjudged":
				e.Unjudged = evalBool(t, value)
			default:
				t.Fatalf("%s: unknown Exemption field %s", path, key)
			}
		}
		out = append(out, e)
	}
	return out
}

func evalString(t *testing.T, expr ast.Expr, consts map[string]ast.Expr) string {
	t.Helper()
	switch v := expr.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(v.Value)
		if err != nil {
			t.Fatal(err)
		}
		return s
	case *ast.Ident:
		if def, found := consts[v.Name]; found {
			return evalString(t, def, consts)
		}
	case *ast.BinaryExpr:
		if v.Op == token.ADD {
			return evalString(t, v.X, consts) + evalString(t, v.Y, consts)
		}
	}
	t.Fatalf("cannot evaluate %T as a string", expr)
	return ""
}

func evalBool(t *testing.T, expr ast.Expr) bool {
	t.Helper()
	if ident, isIdent := expr.(*ast.Ident); isIdent && (ident.Name == "true" || ident.Name == "false") {
		return ident.Name == "true"
	}
	t.Fatalf("cannot evaluate %T as a bool", expr)
	return false
}
