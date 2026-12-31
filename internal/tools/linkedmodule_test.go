package tools_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// The walks over a project follow no link, while go runs inside a linked module directory: its
// code is built and tested and its suppressions are read by nothing. Refusing the configuration and
// failing the step are both sound; passing is not.
func TestASuppressionInALinkedModuleIsNotPassedOver(t *testing.T) {
	t.Parallel()
	for name, target := range map[string]string{"outside the project": "", "below testdata": "testdata/real"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := fixture(t, nestedProject(map[string]string{"qa/go-qa.toml": "modules = [\"linked\"]\n"}))
			real := t.TempDir()
			if target != "" {
				real = filepath.Join(root, filepath.FromSlash(target))
				if err := os.MkdirAll(real, 0o750); err != nil {
					t.Fatal(err)
				}
			}
			for file, text := range map[string]string{
				"go.mod": "module example.com/linked\n\ngo 1.26\n",
				"a.go":   "// Package linked is reached through a link.\npackage linked\n\nvar _ = 1 //nolint\n",
			} {
				if err := os.WriteFile(filepath.Join(real, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(real, filepath.Join(root, "linked")); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(root, "")
			if err != nil {
				return
			}
			outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "suppression")
			if outcome.Kind != pipeline.KindFailed {
				t.Errorf("got %+v\n%s", outcome, stderr)
			}
		})
	}
}
