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
		"to an ignored file": {config: unreadable, location: "local/golangci.yml", target: func(string) string { return "local/golangci.yml" }, refused: true},
		"absolute":           {config: unreadable, location: "shared/golangci.yml", target: func(root string) string { return filepath.Join(root, "shared", "golangci.yml") }, refused: true},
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
			if err := os.Symlink(row.target(root), filepath.Join(root, ".golangci.yml")); err != nil {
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
