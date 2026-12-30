package runners_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// go mod verify reads the module cache, so an edit under vendor/, which the build compiles, is
// seen only by comparing it with what go mod vendor writes.
func TestModComparesVendorWithTheModules(t *testing.T) {
	const source = "package dep\n\nfunc F() {}\n"
	for name, row := range map[string]struct {
		change func(vendored string) error
		file   string
	}{
		"as written": {change: func(string) error { return nil }},
		"edited": {file: "vendor/example.com/dep/dep.go", change: func(vendored string) error {
			return os.WriteFile(filepath.Join(vendored, "dep.go"), []byte(source+"\nfunc G() {}\n"), fileMode)
		}},
		"added": {file: "vendor/example.com/dep/extra.go", change: func(vendored string) error {
			return os.WriteFile(filepath.Join(vendored, "extra.go"), []byte("package dep\n"), fileMode)
		}},
		"removed": {file: "vendor/example.com/dep/dep.go", change: func(vendored string) error {
			return os.Remove(filepath.Join(vendored, "dep.go"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := module(t, map[string]string{
				"main.go":    "package main\n\nimport \"example.com/dep\"\n\nfunc main() { dep.F() }\n",
				"go.mod":     "module example.com/fixture\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n",
				"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"dep/dep.go": source,
			})
			vendoring, err := runners.Capture(ctx(), dir, "go", "mod", "vendor")
			if err != nil || vendoring.Code != 0 {
				t.Fatalf("go mod vendor: %v %s", err, vendoring.Combined())
			}
			if err := row.change(filepath.Join(dir, "vendor", "example.com", "dep")); err != nil {
				t.Fatal(err)
			}
			problems, err := runners.Mod(ctx(), dir)
			if err != nil {
				t.Fatal(err)
			}
			if row.file == "" {
				if len(problems) != 0 {
					t.Errorf("got %q", problems)
				}
				return
			}
			if len(problems) != 1 || !strings.Contains(problems[0], row.file) {
				t.Errorf("got %q, want one naming %s", problems, row.file)
			}
		})
	}
}
