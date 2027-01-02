package testreads_test

import (
	"reflect"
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
