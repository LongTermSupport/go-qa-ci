package bashlimitscore_test

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	bashlimitscore "github.com/LongTermSupport/go-qa-ci/internal/bashlimitscore"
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
	exempt, err := readExemptionTable(filepath.Join(root, policyDir, "exempt.go"), "Exemptions")
	if err != nil {
		t.Fatal(err)
	}
	owned, err := readExemptionTable(filepath.Join(root, policyDir, "daemonowned.go"), "DaemonOwnedFiles")
	if err != nil {
		t.Fatal(err)
	}
	if len(exempt) == 0 {
		t.Fatalf("%s holds no exemptions: the policy path is probably wrong, and a pass would prove nothing", policyDir)
	}
	t.Logf("policy: %d exemptions, %d daemon-owned files", len(exempt), len(owned))
	res, err := bashlimitscore.Run(context.Background(), bashlimitscore.OSGit{}, bashlimitscore.Options{
		Root:      root,
		Allowlist: allowlist,
		Policy:    bashlimitscore.Policy{Exemptions: exempt, DaemonOwned: owned},
	}, bashlimitscore.ModeCheck)
	if err != nil {
		t.Fatalf("no verdict: %v", err)
	}
	for _, f := range res.Findings {
		t.Errorf("finding: %+v", f)
	}
	if !strings.Contains(res.Verdict, " bash files") {
		t.Errorf("the run says %q: it judged no bash files, and a pass would prove nothing", res.Verdict)
	}
	t.Logf("verdict: %s (%d notes)", res.Verdict, len(res.Notes))
}

// The reader of a consumer's tables is the part of the golden comparison a consumer would run
// first, so it is tested here, always: positional entries, keyed entries, a constant, a
// concatenation, and the shapes it must refuse with a position.
func TestExemptionTableReaderReadsTheShapesConsumersUse(t *testing.T) {
	got, err := readExemptionTable("testdata/golden/exempt.go", "Exemptions")
	if err != nil {
		t.Fatal(err)
	}
	want := []bashlimitscore.Exemption{
		{Pattern: "tests/", Reason: "test suites", Tests: true},
		{Pattern: "vendor/", Reason: "vendored", Unjudged: true},
		{Pattern: "skills/a/", Reason: "daemon-owned skill scripts, replaced on upgrade"},
		{Pattern: "skills/b/", Reason: "kept: because"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("entry %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if _, err := readExemptionTable("testdata/golden/exempt.go", "Missing"); err == nil {
		t.Error("a table that is not there must be an error")
	}
}

func TestExemptionTableReaderRefusesWhatItCannotReadWithAPosition(t *testing.T) {
	for name, table := range map[string]string{
		"PointerEntry":   "pointer entry",
		"FifthField":     "fifth positional field",
		"VariableString": "not a constant",
		"CallString":     "a call",
	} {
		_, err := readExemptionTable("testdata/golden/bad.go", name)
		if err == nil || !strings.Contains(err.Error(), "bad.go:") {
			t.Errorf("%s (%s): got %v, want an error naming bad.go and a line", name, table, err)
		}
	}
}

// readExemptionTable reads the composite literal assigned to the package variable name in the
// Go file at path: a []Exemption whose entries are positional (Pattern, Reason, Tests, Unjudged)
// or keyed, with string literals, constants of the same file, concatenations, and true or false.
// Anything else is an error naming the file and line; the file is parsed, never executed.
func readExemptionTable(path, name string) ([]bashlimitscore.Exemption, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	consts, table := findDecls(file, name)
	if table == nil {
		return nil, fmt.Errorf("%s holds no composite literal named %s", path, name)
	}
	at := func(n ast.Node) string { return fset.Position(n.Pos()).String() }
	var out []bashlimitscore.Exemption
	for _, elt := range table.Elts {
		entry, isLit := elt.(*ast.CompositeLit)
		if !isLit {
			return nil, fmt.Errorf("%s: an entry of %s is not a composite literal (a pointer entry?)", at(elt), name)
		}
		e, err := readEntry(entry, consts, at)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// findDecls returns the file's constants by name and the composite literal assigned to name.
func findDecls(file *ast.File, name string) (map[string]ast.Expr, *ast.CompositeLit) {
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
				if lit, isLit := value.Values[i].(*ast.CompositeLit); isLit && ident.Name == name {
					table = lit
				}
			}
		}
	}
	return consts, table
}

// readEntry reads one positional or keyed Exemption literal.
func readEntry(entry *ast.CompositeLit, consts map[string]ast.Expr, at func(ast.Node) string) (bashlimitscore.Exemption, error) {
	var e bashlimitscore.Exemption
	positional := []string{"Pattern", "Reason", "Tests", "Unjudged"}
	for i, field := range entry.Elts {
		key, value := "", field
		if kv, keyed := field.(*ast.KeyValueExpr); keyed {
			ident, isIdent := kv.Key.(*ast.Ident)
			if !isIdent {
				return e, fmt.Errorf("%s: a field key that is not a name", at(kv))
			}
			key, value = ident.Name, kv.Value
		} else {
			if i >= len(positional) {
				return e, fmt.Errorf("%s: a fifth positional field", at(field))
			}
			key = positional[i]
		}
		if err := setField(&e, key, value, consts, at); err != nil {
			return e, err
		}
	}
	return e, nil
}

func setField(e *bashlimitscore.Exemption, key string, value ast.Expr, consts map[string]ast.Expr, at func(ast.Node) string) error {
	switch key {
	case "Pattern", "Reason":
		s, err := evalString(value, consts, at)
		if err != nil {
			return err
		}
		if key == "Pattern" {
			e.Pattern = s
		} else {
			e.Reason = s
		}
	case "Tests", "Unjudged":
		ident, isIdent := value.(*ast.Ident)
		if !isIdent || (ident.Name != "true" && ident.Name != "false") {
			return fmt.Errorf("%s: %s is not the literal true or false", at(value), key)
		}
		if key == "Tests" {
			e.Tests = ident.Name == "true"
		} else {
			e.Unjudged = ident.Name == "true"
		}
	default:
		return fmt.Errorf("%s: unknown Exemption field %s", at(value), key)
	}
	return nil
}

func evalString(expr ast.Expr, consts map[string]ast.Expr, at func(ast.Node) string) (string, error) {
	switch v := expr.(type) {
	case *ast.BasicLit:
		return strconv.Unquote(v.Value)
	case *ast.Ident:
		if def, found := consts[v.Name]; found {
			return evalString(def, consts, at)
		}
		return "", fmt.Errorf("%s: %s is not a constant of this file", at(expr), v.Name)
	case *ast.BinaryExpr:
		if v.Op != token.ADD {
			return "", errors.New(at(expr) + ": only + joins strings")
		}
		left, err := evalString(v.X, consts, at)
		if err != nil {
			return "", err
		}
		right, err := evalString(v.Y, consts, at)
		return left + right, err
	}
	return "", fmt.Errorf("%s: cannot read %T as a string (a call?)", at(expr), expr)
}
