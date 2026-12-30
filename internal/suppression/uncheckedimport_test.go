package suppression_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

// go's ./... leaves out testdata and directories that start with _, but an import still compiles a
// package there into the program, where nothing lints, vets or tests it. An import of one from a
// file that is not a test is reported.
func TestScanReportsAnImportOfAPackageNoGateReads(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"go.mod": "module example.com/fixture\n\ngo 1.26\n",
		"main.go": "package main\n\nimport (\n\t\"example.com/elsewhere/testdata/theirs\"\n\t\"example.com/fixture/_held\"\n" +
			"\t\"example.com/fixture/internal/testdata/hidden\"\n\t\"example.com/fixture/internal/shown\"\n)\n\nfunc main() {}\n",
		"main_test.go":        "package main\n\nimport _ \"example.com/fixture/testdata/helper\"\n",
		"sub/go.mod":          "module example.com/other\n\ngo 1.26\n",
		"sub/a.go":            "package a\n\nimport _ \"example.com/other/_held\"\nimport _ \"example.com/other/testd\\x61ta\"\n",
		"testdata/in/in.go":   "package in\n\nimport _ \"example.com/fixture/testdata/more\"\n",
		"internal/shown/s.go": "package shown\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, scope := range [][]string{nil, {"main.go", "sub"}} {
		result, err := suppression.Scan(dir, suppression.Options{Scope: scope})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range result.Suppressions {
			got = append(got, s.String())
		}
		want := []string{"go::unchecked-import@main.go:5", "go::unchecked-import@main.go:6", "go::unchecked-import@sub/a.go:3", "go::unchecked-import@sub/a.go:4"}
		if !slices.Equal(got, want) {
			t.Errorf("scope %v: got %v, want %v", scope, got, want)
		}
	}
}
