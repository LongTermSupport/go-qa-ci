package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// ignoredDirFixture is a git work tree whose ignored directory holds Go that no commit contains
// and that cannot be judged: a byte order mark, a syntax error and two packages in one directory
// (issue 70).
func ignoredDirFixture(t *testing.T) string {
	t.Helper()
	return gitWorkTree(t, map[string]string{
		".gitignore":            "untracked/\n",
		"p/p.go":                "// Package p is a fixture.\npackage p\n",
		"untracked/dist/bom.go": "\xef\xbb\xbfpackage bom\n",
		"untracked/dist/bad.go": "package bad\n\nfmt.Println()\n",
		"untracked/dist/a.go":   "package main\n",
		"untracked/dist/b.go":   "package other\n",
	})
}

// gitWorkTree writes files as a fixture module and makes it a git work tree with everything added.
func gitWorkTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := fixture(t, files)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
		cmd := launchtest.Command(t, "git", append([]string{"-c", "init.defaultBranch=main"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

func TestFmtIgnoresAGitIgnoredDirectory(t *testing.T) {
	t.Parallel()
	root := ignoredDirFixture(t)
	outcome, stderr := runStep(t, tools.Context{Root: root}, "fmt")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "untracked") {
		t.Fatalf("an ignored directory was judged (issue 70): %+v\n%s", outcome, stderr)
	}
}

func TestFmtGivenAFileListLeavesTestdataAlone(t *testing.T) {
	t.Parallel()
	root := gitWorkTree(t, map[string]string{
		".gitignore":           "untracked/\n",
		"p/p.go":               "// Package p is a fixture.\npackage p\n",
		"p/testdata/golden.go": unformattedCode,
		"p/_old/x.go":          unformattedCode,
		"untracked/dist/a.go":  "package main\n",
	})
	outcome, stderr := runStep(t, tools.Context{Root: root, Fix: true}, "fmt")
	if outcome.Kind != pipeline.KindPassed {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	for _, name := range []string{"p/testdata/golden.go", "p/_old/x.go"} {
		if got := readFixture(t, root, name); got != unformattedCode {
			t.Errorf("%s was rewritten: Go leaves such a directory out of ./..., so a file list must too: %q", name, got)
		}
	}
	if strings.Contains(stderr, "note[fmt]") {
		t.Errorf("a file the run leaves alone was reported as rewritten:\n%s", stderr)
	}
}

func TestSuppressionIgnoresAGitIgnoredDirectory(t *testing.T) {
	t.Parallel()
	root := ignoredDirFixture(t)
	outcome, stderr := runStep(t, tools.Context{Root: root}, "suppression")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "untracked") {
		t.Fatalf("an ignored directory was judged (issue 70): %+v\n%s", outcome, stderr)
	}
}

func TestGolangciIgnoresAGitIgnoredDirectory(t *testing.T) {
	t.Parallel()
	root := ignoredDirFixture(t)
	outcome, stderr := runStep(t, tools.Context{Root: root}, "golangci")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "untracked") {
		t.Fatalf("an ignored directory was judged (issue 70): %+v\n%s", outcome, stderr)
	}
}

func TestModIgnoresAGitIgnoredDirectory(t *testing.T) {
	t.Parallel()
	root := ignoredDirFixture(t)
	outcome, stderr := runStep(t, tools.Context{Root: root}, "mod")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "untracked") {
		t.Fatalf("an ignored directory was judged (issue 70): %+v\n%s", outcome, stderr)
	}
}

func TestModIgnoresAnIgnoredDirectoryThatImportsAnotherModule(t *testing.T) {
	t.Parallel()
	root := gitWorkTree(t, map[string]string{
		".gitignore":           "untracked/\n",
		"p/p.go":               "// Package p is a fixture.\npackage p\n",
		"untracked/dep/dep.go": "package dep\n\nimport _ \"github.com/pelletier/go-toml/v2\"\n",
	})
	outcome, stderr := runStep(t, tools.Context{Root: root}, "mod")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "untracked") || strings.Contains(stderr, "go-toml") {
		t.Fatalf("an ignored directory's import changed the verdict (issue 70): %+v\n%s", outcome, stderr)
	}
}

func TestAShardDealsOnlyThePackagesGitPublishes(t *testing.T) {
	t.Parallel()
	root := ignoredDirFixture(t)
	_, stderr := runStep(t, tools.Context{Root: root, Shard: tools.Shard{Index: 1, Count: 1}, CoverageOut: t.TempDir()}, "test")
	if !strings.Contains(stderr, "shard 1 of 1: 1 of 1 packages") || strings.Contains(stderr, "untracked") {
		t.Fatalf("the shard dealt packages git does not publish (issue 70):\n%s", stderr)
	}
}
