package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// A module a go.work uses has its own go.mod, which the root's tidy check never reads.
func TestModChecksTheGoModOfAUsedModule(t *testing.T) {
	t.Parallel()
	const unused = "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n"
	for name, row := range map[string]struct {
		extraGoMod string
		failed     bool
	}{
		"untidy": {extraGoMod: extraMod + unused, failed: true},
		"tidy":   {extraGoMod: extraMod},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{
				"go.work":          "go 1.26\n\nuse (\n\t.\n\t./extra\n)\n",
				"extra/go.mod":     row.extraGoMod,
				"extra/a.go":       "package extra\n",
				"extra/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
			}))
			outcome, stderr := runStep(t, tools.Context{Root: root}, "mod")
			if row.failed != (outcome.Kind == pipeline.KindFailed) || row.failed != strings.Contains(stderr, "extra: go.mod or go.sum is not tidy") {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
