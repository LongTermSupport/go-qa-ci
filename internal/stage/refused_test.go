package stage_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/stage"
)

// A stage is not handed every file of a repository git refuses, as if nothing were ignored.
func TestAStageDoesNotChooseFilesOfARepositoryGitRefuses(t *testing.T) {
	root := t.TempDir()
	cmd := launchtest.Command(t, "git", "init", "-q")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	for name, text := range map[string]string{"a.sh": "true\n", ".git/config": "[broken\n"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := stage.Stage{Name: "s", Files: []string{"*.sh"}}.MatchingFiles(root, nil)
	if err == nil {
		t.Errorf("got %v and no error", got)
	}
}
