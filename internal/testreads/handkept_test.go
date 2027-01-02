package testreads_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
)

const runtimeBase = `func TestX(t *testing.T) { d, _ := os.Getwd(); _ = filepath.Join(d, "a") }`

func TestAPatternSeveralDeclarationsGiveIsNamedOnce(t *testing.T) {
	first := changed.Read{Files: []string{"scripts/**"}, Packages: []string{"tests/reads"}}
	second := changed.Read{Files: []string{"scripts/**", "leaf/**"}, Packages: []string{"tests/..."}}
	got := check(t, source(runtimeBase), first, second).HandKept
	want := []testreads.HandKept{{Package: "tests/reads", Source: "a path built on os.Getwd", Files: []string{"scripts/**", "leaf/**"}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

// go list reports a package git ignores, whose name the repository need not hold anywhere.
func TestAPackageGitIgnoresIsNotNamed(t *testing.T) {
	got := checkWith(t, source("func TestX(t *testing.T) {}"), map[string]string{
		".gitignore":            "tests/local/\n",
		"tests/local/x_test.go": source(runtimeBase),
	}, changed.Read{Files: []string{"scripts/**"}, Packages: []string{"tests/..."}}).HandKept
	if len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// A finding would name the ignored directory and ask for a declaration of a package the
// project does not hold.
func TestATreeAPackageGitIgnoresOpensIsNotReported(t *testing.T) {
	got := checkWith(t, source("func TestX(t *testing.T) {}"), map[string]string{
		".gitignore":            "tests/local/\n",
		"tests/local/x_test.go": source(`func TestX(t *testing.T) { _ = os.DirFS("..") }`),
	}).Undeclared
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// A package whose files are all links holds no published regular file, and git does not ignore
// it: its name is in the repository.
func TestAPackageOfLinkedFilesAloneIsNamed(t *testing.T) {
	dir := linkedPackage(t, source(runtimeBase))
	result, err := testreads.Check(t.Context(), testreads.Options{
		Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml",
		Reads: []changed.Read{{Files: []string{"scripts/**"}, Packages: []string{"tests/..."}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []testreads.HandKept{{Package: "tests/linked", Source: "a path built on os.Getwd", Files: []string{"scripts/**"}}}
	if !reflect.DeepEqual(result.HandKept, want) {
		t.Fatalf("got %+v", result.HandKept)
	}
}

// TestMain's change of directory is known in TestMain and not in the tests it runs.
func TestATreeCallAfterTestMainMovesIsReportedOutsideTestMainOnly(t *testing.T) {
	const moves = "func TestMain(m *testing.M) {\n\tdir, _ := os.MkdirTemp(\"\", \"x\")\n\t_ = os.Chdir(dir)\n"
	for name, row := range map[string]struct {
		decls string
		want  int
	}{
		"in a test":   {moves + "\tm.Run()\n}\n\nfunc TestX(t *testing.T) { _ = os.DirFS(\"..\") }", 1},
		"in TestMain": {moves + "\t_ = os.DirFS(\"..\")\n\tm.Run()\n}", 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(row.decls)).Undeclared; len(got) != row.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// linkedPackage is a project holding tests/linked, whose one file is a link to test.
func linkedPackage(t *testing.T, test string) string {
	t.Helper()
	dir := project(t, source("func TestX(t *testing.T) {}"))
	for _, made := range []string{"shared", "tests/linked"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(made)), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "shared", "x_test.go.txt"), []byte(test), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../shared/x_test.go.txt", filepath.Join(dir, "tests", "linked", "x_test.go")); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Git publishes the links, so the package is the project's and what it opens is reported.
func TestATreeOpenedByAPackageOfLinkedFilesAloneIsReported(t *testing.T) {
	dir := linkedPackage(t, source(`func TestX(t *testing.T) { _ = os.DirFS("..") }`))
	result, err := testreads.Check(t.Context(), testreads.Options{Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Undeclared) != 1 || !strings.Contains(result.Undeclared[0].Message, `packages = ["tests/linked"]`) {
		t.Fatalf("got %v", result.Undeclared)
	}
}
