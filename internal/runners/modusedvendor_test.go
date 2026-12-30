package runners_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// A module a go.work uses has its vendor/ compared like any other.
func TestModUsedComparesVendor(t *testing.T) {
	dir := module(t, map[string]string{
		"main.go":    "package main\n\nimport \"example.com/dep\"\n\nfunc main() { dep.F() }\n",
		"go.mod":     "module example.com/fixture\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go": "package dep\n\nfunc F() {}\n",
	})
	vendoring, err := runners.Capture(ctx(), dir, "go", "mod", "vendor")
	if err != nil || vendoring.Code != 0 {
		t.Fatalf("go mod vendor: %v %s", err, vendoring.Combined())
	}
	if err := os.WriteFile(filepath.Join(dir, "vendor", "example.com", "dep", "dep.go"), []byte("package dep\n\nfunc F() { F() }\n"), fileMode); err != nil {
		t.Fatal(err)
	}
	problems, err := runners.ModUsed(ctx(), dir, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "vendor/example.com/dep/dep.go") {
		t.Errorf("got %q", problems)
	}
}
