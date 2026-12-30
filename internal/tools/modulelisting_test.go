package tools_test

import (
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// A narrowed run reaches a listed module however its path is written.
func TestNarrowedRunReachesAnUncleanListedModule(t *testing.T) {
	t.Parallel()
	for _, listed := range []string{"./extra", "extra/"} {
		t.Run(listed, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{
				"extra/go.mod":     extraMod + "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n",
				"extra/a.go":       "package extra\n",
				"extra/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"qa/go-qa.toml":    "modules = [\"" + listed + "\"]\n",
			}))
			cfg, err := config.Load(root, "")
			if err != nil {
				t.Fatal(err)
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg, Scope: []string{"extra/a.go"}}, "mod")
			if outcome.Kind != pipeline.KindFailed {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}

// A go.work member whose only Go is a tools.go behind a build tag has to be listed, so the
// per-module steps have to pass over it.
func TestListedModuleOfATaggedToolsFilePasses(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"golangci", "mod", "build", "test"} {
		t.Run(step, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{
				"go.work":        "go 1.26\n\nuse (\n\t.\n\t./extra\n)\n",
				"extra/go.mod":   extraMod,
				"extra/tools.go": "//go:build tools\n\npackage extra\n",
				"qa/go-qa.toml":  "modules = [\"extra\"]\n",
			}))
			cfg, err := config.Load(root, "")
			if err != nil {
				t.Fatal(err)
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, step)
			if outcome.Kind == pipeline.KindFailed {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
