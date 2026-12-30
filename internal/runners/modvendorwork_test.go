package runners_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

const vendoredMain = "package main\n\nimport \"example.com/dep\"\n\nfunc main() { dep.F() }\n"

// go mod vendor cannot load a module whose go.mod lacks a requirement, so the comparison is left
// until go.mod is tidy, and the tidiness finding is the one reported.
func TestModReportsAnUntidyVendoredModuleAsUntidy(t *testing.T) {
	dir := module(t, map[string]string{
		"main.go":            vendoredMain,
		"go.mod":             "module example.com/fixture\n\ngo 1.26\n\nreplace example.com/dep => ./dep\n",
		"dep/go.mod":         "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go":         "package dep\n\nfunc F() {}\n",
		"vendor/modules.txt": "",
	})
	problems, err := runners.Mod(ctx(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "not tidy") {
		t.Errorf("got %q", problems)
	}
}

// A workspace's vendor/ is written by go work vendor.
func TestModComparesAWorkspaceVendor(t *testing.T) {
	for name, edited := range map[string]bool{"as written": false, "edited": true} {
		t.Run(name, func(t *testing.T) {
			dir := module(t, map[string]string{
				"go.work":    "go 1.26\n\nuse .\n",
				"main.go":    vendoredMain,
				"go.mod":     "module example.com/fixture\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n",
				"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"dep/dep.go": "package dep\n\nfunc F() {}\n",
			})
			vendoring, err := runners.Capture(ctx(), dir, "go", "work", "vendor")
			if err != nil || vendoring.Code != 0 {
				t.Fatalf("go work vendor: %v %s", err, vendoring.Combined())
			}
			if edited {
				if err := os.WriteFile(filepath.Join(dir, "vendor", "example.com", "dep", "dep.go"), []byte("package dep\n\nfunc F() { F() }\n"), fileMode); err != nil {
					t.Fatal(err)
				}
			}
			problems, err := runners.Mod(ctx(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if edited != (len(problems) == 1 && strings.Contains(problems[0], "go work vendor")) || !edited && len(problems) != 0 {
				t.Errorf("got %q", problems)
			}
		})
	}
}
