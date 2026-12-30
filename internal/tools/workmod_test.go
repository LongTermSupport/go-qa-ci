package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// A listed module that a go.work uses may import another module of the workspace with no replace
// directive, as go.work resolves that; its go.mod is judged all the same.
func TestModChecksTheGoModOfAUsedModule(t *testing.T) {
	t.Parallel()
	const (
		unused  = "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n"
		imports = "package extra\n\nimport _ \"example.com/sib\"\n"
		plain   = "package extra\n"
	)
	for name, row := range map[string]struct {
		extraGoMod, source string
		add                map[string]string
		failed             bool
		want               string
	}{
		// Neither the module's own path nor one no module of the workspace has is a sibling's.
		"an own path mistyped":      {extraGoMod: extraMod, source: "package extra\n\nimport _ \"example.com/extra/nope\"\n", failed: true, want: "extra: go mod tidy failed"},
		"an unknown import":         {extraGoMod: extraMod, source: "package extra\n\nimport _ \"example.com/nowhere\"\n", failed: true, want: "extra: go mod tidy failed"},
		"untidy":                    {extraGoMod: extraMod + unused, source: plain, failed: true},
		"tidy":                      {extraGoMod: extraMod, source: plain},
		"imports a sibling":         {extraGoMod: extraMod, source: imports},
		"sibling and unused module": {extraGoMod: extraMod + unused, source: imports, failed: true},
		"another repository":        {extraGoMod: extraMod + unused, source: plain, add: map[string]string{"extra/.git": "gitdir: ../.git/modules/extra\n"}},
		"left out": {extraGoMod: extraMod + unused, source: plain, add: map[string]string{
			"qa/go-qa.toml": "[[modules_left_out]]\npath = \"extra\"\nreason = \"a planted project\"\n",
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{
				"go.work":          "go 1.26\n\nuse (\n\t.\n\t./extra\n\t./sib\n)\n",
				"extra/go.mod":     row.extraGoMod,
				"extra/a.go":       row.source,
				"extra/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"sib/go.mod":       "module example.com/sib\n\ngo 1.26\n",
				"sib/a.go":         "package sib\n",
			}
			for file, text := range row.add {
				files[file] = text
			}
			root := fixture(t, nestedProject(files))
			cfg, err := config.Load(root, "")
			if err != nil {
				t.Fatal(err)
			}
			// The two rows that pass over extra leave it unlisted.
			cfg.Modules = []string{"extra", "sib"}
			if name == "another repository" || name == "left out" {
				cfg.Modules = []string{"sib"}
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "mod")
			want := row.want
			if want == "" {
				want = "extra: go.mod or go.sum is not tidy"
			}
			if row.failed != (outcome.Kind == pipeline.KindFailed) || row.failed != strings.Contains(stderr, want) {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
