package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// A project keeps its rules in a nested module: a change to a file the driver is built from widens
// a --changed run, a change to a test file or fixture of the rule packages does not, because it is
// not compiled into the analyzer and cannot change a verdict.
func TestOnlyTheFilesTheDriverIsBuiltFromAreRuleSources(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"go.mod":                           "module example.com/app\n\ngo 1.26\n",
		"app.go":                           "package app\n",
		"qa/go.mod":                        "module example.com/qa\n\ngo 1.26\n",
		"qa/driver/main.go":                "package main\n\nimport _ \"example.com/qa/rules\"\n\nfunc main() {}\n",
		"qa/rules/rules.go":                "package rules\n\nimport _ \"embed\"\n\n//go:embed table.txt\nvar table string\n",
		"qa/rules/table.txt":               "owners\n",
		"qa/rules/rules_test.go":           "package rules\n",
		"qa/rules/other_test.go":           "package rules_test\n",
		"qa/rules/testdata/src/fixture.go": "package fixture\n",
		"qa/toolchain/helper_test.go":      "package toolchain\n",
	})
	sources, err := widenSources(context.Background(), root, config.Config{Analyzers: config.Analyzers{Module: "qa", Driver: "./driver"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []string{"qa/driver/main.go", "qa/rules/rules.go", "qa/rules/table.txt"} {
		if !slices.Contains(sources.files, rule) {
			t.Errorf("%s is built into the driver but is not a rule source: %v", rule, sources.files)
		}
	}
	for _, notRule := range []string{"qa/rules/rules_test.go", "qa/rules/other_test.go", "qa/rules/testdata/src/fixture.go", "qa/toolchain/helper_test.go", "app.go"} {
		if slices.Contains(sources.files, notRule) {
			t.Errorf("%s is not built into the driver but widens the run", notRule)
		}
	}
	if slices.Contains(sources.dirs, "qa") {
		t.Errorf("the whole analyzer module %q widens the run: %v", "qa", sources.dirs)
	}
}

// When the build closure cannot be listed, the whole module widens: always safe.
func TestAnUnlistableDriverWidensTheWholeModule(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"qa/go.mod": "module example.com/qa\n\ngo 1.26\n"})
	sources, err := widenSources(context.Background(), root, config.Config{Analyzers: config.Analyzers{Module: "qa", Driver: "./missing"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(sources.dirs, "qa") {
		t.Errorf("an unlistable driver must widen the module directory: %v", sources.dirs)
	}
}
