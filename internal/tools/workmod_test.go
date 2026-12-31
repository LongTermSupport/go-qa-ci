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
		unused    = "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./dep\n"
		imports   = "package extra\n\nimport _ \"example.com/sib\"\n"
		plain     = "package extra\n"
		toolsFile = "// Package extra pins tools.\n\n//go:build tools\n\npackage extra\n"
	)
	for name, row := range map[string]struct {
		extraGoMod, source string
		add                map[string]string
		failed             bool
		want               string
		modules            []string
		analyzers          string
	}{
		"named by analyzers.module":  {extraGoMod: extraMod + unused, source: plain, failed: true, modules: []string{"sib"}, analyzers: "extra"},
		"listed with a dot or slash": {extraGoMod: extraMod, source: imports, modules: []string{"./extra", "sib/"}},
		// A module of requirements alone needs no listing, and its go.mod is checked all the same.
		"holds no Go": {extraGoMod: extraMod + unused, failed: true, modules: []string{"sib"}},
		// Go that only the tools tag builds is no more to lint or test than none.
		"only a tools.go":            {extraGoMod: extraMod, modules: []string{"sib"}, add: map[string]string{"extra/tools.go": toolsFile}},
		"only a tools.go, untidy":    {extraGoMod: extraMod + unused, failed: true, modules: []string{"sib"}, add: map[string]string{"extra/tools.go": toolsFile}},
		"a file beside the tools.go": {extraGoMod: extraMod, source: plain, failed: true, want: "gqaci.mod.unlisted", modules: []string{"sib"}, add: map[string]string{"extra/tools.go": toolsFile}},
		// go reads no constraint that shares its line with a comment before it.
		"a tools tag go ignores": {extraGoMod: extraMod, failed: true, want: "gqaci.mod.unlisted", modules: []string{"sib"}, add: map[string]string{"extra/tools.go": "// Package extra pins tools.\n\n/* c */ //go:build tools\n\npackage extra\n"}},
		// go skips a byte order mark.
		"a tools.go after a byte order mark": {extraGoMod: extraMod, modules: []string{"sib"}, add: map[string]string{"extra/tools.go": "\ufeff//go:build tools\n\npackage extra\n"}},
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
				"extra/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"sib/go.mod":       "module example.com/sib\n\ngo 1.26\n",
				"sib/a.go":         "package sib\n",
			}
			if row.source != "" {
				files["extra/a.go"] = row.source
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
			if row.modules != nil {
				cfg.Modules = row.modules
			}
			cfg.Analyzers.Module = row.analyzers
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
