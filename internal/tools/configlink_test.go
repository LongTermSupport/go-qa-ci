package tools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// golangci-lint quotes a configuration it cannot read, and a link may lead to a file no commit
// holds: such a configuration is refused before the tool runs. A link within the project stays.
func TestGolangciDoesNotReadAConfigurationThroughALinkToAFileGitDoesNotHold(t *testing.T) {
	t.Parallel()
	const unreadable = "quotable: [\n"
	for name, row := range map[string]struct {
		target   func(root string) string
		config   string
		refused  bool
		location string
	}{
		"to an ignored file":       {config: unreadable, location: "local/golangci.yml", target: func(string) string { return "local/golangci.yml" }, refused: true},
		"absolute":                 {config: unreadable, location: "shared/golangci.yml", target: func(root string) string { return filepath.Join(root, "shared", "golangci.yml") }, refused: true},
		"into git's own directory": {config: "", location: "c/unused", target: func(string) string { return ".git/config" }, refused: true},
		"relative, out of the project": {
			config: "", location: "c/unused", refused: true,
			// The directory above the fixture is the test's own.
			target: func(root string) string { return filepath.Join("..", filepath.Base(root)+".yml") },
		},
		"to a committed file": {
			config: "version: \"2\"\n", location: "shared/golangci.yml",
			target: func(string) string { return "shared/golangci.yml" },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := gitWorkTree(t, map[string]string{
				"c/c.go":     "// Package c is a fixture.\npackage c\n",
				".gitignore": "local/\n",
				row.location: row.config,
			})
			target := row.target(root)
			if strings.HasPrefix(target, "..") {
				if err := os.WriteFile(filepath.Join(root, target), []byte(unreadable), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, filepath.Join(root, ".golangci.yml")); err != nil {
				t.Fatal(err)
			}
			outcome, stderr := runStep(t, tools.Context{Root: root}, "golangci")
			if row.refused != (outcome.Kind == pipeline.KindFailed) || row.refused != strings.Contains(stderr, "is a symbolic link") {
				t.Fatalf("got %+v\n%s", outcome, stderr)
			}
			if strings.Contains(stderr, "quotable") {
				t.Errorf("the linked file is quoted:\n%s", stderr)
			}
		})
	}
}
