package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

const extraMod = "module example.com/extra\n\ngo 1.26\n"

func nestedProject(extra map[string]string) map[string]string {
	files := map[string]string{"p/p.go": "// Package p is a fixture.\npackage p\n"}
	for name, text := range extra {
		files[name] = text
	}
	return files
}

// A go.mod that no setting and no go.work names is read by no per-module step, so the gate says so,
// whether or not the file parses.
func TestModReportsANestedModuleNothingChecks(t *testing.T) {
	t.Parallel()
	for name, goMod := range map[string]string{"sound": extraMod, "does not parse": "module example.com/extra\n\nrequire (\n"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{"extra/go.mod": goMod, "extra/a.go": "package extra\n"}))
			outcome, stderr := runStep(t, tools.Context{Root: root}, "mod")
			if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "gqaci.mod.unlisted") || !strings.Contains(stderr, "extra/go.mod") {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}

// A module that is checked, that go leaves out, that holds no Go, or that the project leaves out
// with its reason is no finding.
func TestModPassesOverAModuleThatNeedsNoListing(t *testing.T) {
	t.Parallel()
	nested := func(dir string) map[string]string {
		return map[string]string{dir + "/go.mod": extraMod, dir + "/a.go": "package extra\n"}
	}
	with := func(files map[string]string, name, text string) map[string]string {
		files[name] = text
		return files
	}
	for name, row := range map[string]struct {
		files   map[string]string
		modules []string
		git     bool
	}{
		"listed":           {files: nested("extra"), modules: []string{"extra"}},
		"used by go.work":  {files: with(nested("extra"), "go.work", "go 1.26\n\nuse (\n\t.\n\t./extra\n)\n")},
		"under testdata":   {files: nested("p/testdata/extra")},
		"under _":          {files: nested("_scratch/extra")},
		"no Go":            {files: map[string]string{"extra/go.mod": extraMod}},
		"a template alone": {files: map[string]string{"templates/go.mod": "module {{.Name}}\n"}},
		// A checked-out submodule, or a clone inside the checkout, is another repository.
		"another repository": {files: with(nested("vendored/sub"), "vendored/sub/.git", "gitdir: ../../.git/modules/sub\n")},
		"git-ignored":        {files: with(nested("untracked"), ".gitignore", "untracked/\n"), git: true},
		"left out": {files: with(nested("fixtures/one"), "qa/go-qa.toml",
			"[[modules_left_out]]\npath = \"fixtures/*\"\nreason = \"planted projects the tests build\"\n")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			write := fixture
			if row.git {
				write = gitWorkTree
			}
			root := write(t, nestedProject(row.files))
			cfg, err := config.Load(root, "")
			if err != nil {
				t.Fatal(err)
			}
			if row.modules != nil {
				cfg.Modules = row.modules
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "mod")
			if strings.Contains(stderr, "gqaci.mod.unlisted") || outcome.Kind != pipeline.KindPassed {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
