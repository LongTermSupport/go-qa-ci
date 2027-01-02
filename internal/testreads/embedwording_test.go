package testreads_test

import (
	"strings"
	"testing"
)

// Outside testdata no file of the directory runs the package, so an embed by another package is
// not what the finding turns on.
func TestAPlainDirectoryHoldingAnotherPackagesEmbeddedFileIsNotSaidToBeAboutThatFile(t *testing.T) {
	const embeds = "package tests\n\nimport _ \"embed\"\n\n// Held is a fixture.\n//go:embed reads/data/held.txt\nvar Held string\n"
	got := checkLinked(t, `t.Log("../reads/data")`, map[string]string{"tests/all.go": embeds, "tests/reads/data/held.txt": "h\n"}, nil)
	if len(got) != 1 || !strings.Contains(got[0], "and run --changed does not run the package when only that changes") {
		t.Fatalf("got %v", got)
	}
}

// A change of the file runs the package that embeds it and so every package importing that one.
func TestTestdataEmbeddedByAnImportedPackageIsNotReported(t *testing.T) {
	const embeds = "package tests\n\nimport _ \"embed\"\n\n// Held is a fixture.\n//go:embed reads/testdata/held.txt\nvar Held string\n"
	source := testOf(`t.Log("../reads/testdata", tests.Held)`, "example.com/m/tests")
	got := checkWith(t, source, map[string]string{"tests/all.go": embeds, "tests/reads/testdata/held.txt": "h\n"}).Undeclared
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
