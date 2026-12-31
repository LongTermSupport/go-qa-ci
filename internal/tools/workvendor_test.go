package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// `go work vendor` did not write what `go mod vendor` left above the modules, and go cannot run
// `go mod vendor` there again, so the finding says what to do.
func TestModSaysWhatToDoWithALeftoverVendorOfAWorkspaceThatIsNoModule(t *testing.T) {
	t.Parallel()
	root := fixture(t, nestedProject(map[string]string{
		"svc/go.work":            "go 1.26\n\nuse ./app\n",
		"svc/app/go.mod":         "module example.com/app\n\ngo 1.26\n",
		"svc/app/a.go":           "package app\n",
		"svc/vendor/modules.txt": "# example.com/dep v0.0.0\n## explicit\n",
		"qa/go-qa.toml":          "modules = [\"svc/app\"]\n",
	}))
	cfg, err := config.Load(root, "")
	if err != nil {
		t.Fatal(err)
	}
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "mod")
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "svc: vendor/ was not written by `go work vendor`") {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
}

// A go.work above its modules holds their vendor/, which no module's own directory shows, and the
// build compiles it.
func TestModComparesTheVendorOfAWorkspaceThatIsNoModule(t *testing.T) {
	t.Parallel()
	for name, edited := range map[string]bool{"as written": false, "edited": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{
				"svc/go.work":    "go 1.26\n\nuse ./app\n",
				"svc/app/go.mod": "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
				"svc/app/a.go":   "package app\n\nimport \"example.com/dep\"\n\nfunc A() { dep.F() }\n",
				"svc/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"svc/dep/dep.go": "package dep\n\nfunc F() {}\n",
				"qa/go-qa.toml":  "modules = [\"svc/app\", \"svc/dep\"]\n",
			}))
			vendoring, err := runners.Capture(t.Context(), filepath.Join(root, "svc"), "go", "work", "vendor")
			if err != nil || vendoring.Code != 0 {
				t.Fatalf("go work vendor: %v %s", err, vendoring.Combined())
			}
			if edited {
				vendored := filepath.Join(root, "svc", "vendor", "example.com", "dep", "dep.go")
				if err := os.WriteFile(vendored, []byte("package dep\n\nfunc F() { F() }\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := config.Load(root, "")
			if err != nil {
				t.Fatal(err)
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "mod")
			if edited != (outcome.Kind == pipeline.KindFailed) || edited != strings.Contains(stderr, "vendor/example.com/dep/dep.go") {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
