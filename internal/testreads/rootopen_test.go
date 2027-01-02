package testreads_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
)

// A root opened, or a tree walked, above the package reads whatever is below it.
func TestATreeOpenedAboveThePackageIsReported(t *testing.T) {
	for name, row := range map[string]struct {
		decls, body, files string
	}{
		"DirFS of the parent":     {body: `_ = os.DirFS("..")`, files: `files = ["tests/**"]`},
		"DirFS of the project":    {body: `_ = os.DirFS("../..")`, files: `files = ["**"]`},
		"OpenRoot of a Join":      {body: `_, _ = os.OpenRoot(filepath.Join("..", ".."))`, files: `files = ["**"]`},
		"WalkDir":                 {body: `_ = filepath.WalkDir("../..", nil)`, files: `files = ["**"]`},
		"Walk of a named base":    {decls: `const root = "../.."`, body: `_ = filepath.Walk(root, nil)`, files: `files = ["**"]`},
		"a variable made by Join": {decls: `var root = filepath.Join("..", "..")`, body: `_ = os.DirFS(root)`, files: `files = ["**"]`},
		"a base a helper returns": {decls: `func root() string { return ".." }`, body: `_ = os.DirFS(root())`, files: `files = ["tests/**"]`},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(row.decls+"\n\nfunc TestX(t *testing.T) { "+row.body+" }")).Undeclared
			if len(got) != 1 || !strings.Contains(got[0].Message, row.files) {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestATreeThatNeedsNoDeclarationIsNotReported(t *testing.T) {
	for name, body := range map[string]string{
		"the package's own":         `_ = os.DirFS(".")`,
		"its testdata":              `_ = os.DirFS("testdata")`,
		"a temporary directory":     `_ = os.DirFS(t.TempDir())`,
		"after a change of it":      "t.Chdir(t.TempDir())\n\t_ = os.DirFS(\"..\")",
		"a call that reads no tree": `_, _ = os.Stat("../..")`,
		"out of the project":        `_ = os.DirFS("../../..")`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source("func TestX(t *testing.T) {\n\t"+body+"\n}")).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestADeclarationOfTheTreeAnswersForIt(t *testing.T) {
	reads := changed.Read{Files: []string{"**"}, Packages: []string{"tests/reads"}}
	got := check(t, source("func TestX(t *testing.T) { _ = os.DirFS(\"../..\") }"), reads)
	if len(got.Undeclared) != 0 || len(got.HandKept) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// Any declaration naming the package answers for a tree opened above it, and the package is
// then named as resting on a list kept by hand.
func TestAPartialDeclarationAnswersForATreeAndIsNamedAsHandKept(t *testing.T) {
	reads := changed.Read{Files: []string{"scripts/**"}, Packages: []string{"tests/reads"}}
	got := check(t, source("func TestX(t *testing.T) { _ = os.DirFS(\"../..\") }"), reads)
	want := []testreads.HandKept{{Package: "tests/reads", Source: "os.DirFS on a directory above its package", Files: []string{"scripts/**"}}}
	if len(got.Undeclared) != 0 || !reflect.DeepEqual(got.HandKept, want) {
		t.Fatalf("got %+v", got)
	}
}

// A sibling is not above the package: it is judged as a written path, not as a tree.
func TestASiblingDirectoryIsNoTreeAboveThePackage(t *testing.T) {
	for _, found := range check(t, source("func TestX(t *testing.T) { _ = os.DirFS(\"../../leaf\") }")).Undeclared {
		if strings.Contains(found.Message, "on a directory above its package") {
			t.Fatalf("got %v", found)
		}
	}
}

func TestADeclarationCoveringTheTreeIsNotHandKept(t *testing.T) {
	reads := changed.Read{Files: []string{"tests/**"}, Packages: []string{"tests/reads"}}
	got := check(t, source("func TestX(t *testing.T) { _ = os.DirFS(\"..\") }"), reads)
	if len(got.Undeclared) != 0 || len(got.HandKept) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestATreeOpenedTwiceIsReportedOnce(t *testing.T) {
	body := "func TestX(t *testing.T) {\n\t_ = os.DirFS(\"..\")\n\t_ = os.DirFS(\"..\")\n}"
	if got := check(t, source(body)).Undeclared; len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}
