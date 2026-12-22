package stagerun_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/stage"
	"github.com/LongTermSupport/go-qa-ci/internal/stagerun"
)

// shapeModule is a module whose one test lists a directory outside its own package and fails for a
// file it does not know: the shape guard of go-qa-ci#109.
func shapeModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":         "module shape\n\ngo 1.22\n",
		"rules/rules.go": "package rules\n",
		"rules/shape_test.go": `package rules

import (
	"os"
	"testing"
)

func TestTheListedDirectoryHoldsOnlyKnownFiles(t *testing.T) {
	entries, err := os.ReadDir("../listed")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "known.go" {
			t.Errorf("%s is in no table", e.Name())
		}
	}
}
`,
		"listed/known.go": "package listed\n",
	}
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// run is the stage's go test, as go-qa runs it, and its exit code.
func run(t *testing.T, root string, s stage.Stage) int {
	t.Helper()
	argv, ok := s.Argv(false, nil)
	if !ok {
		t.Fatal("stage skipped")
	}
	out, err := stagerun.Capture(context.Background(), root, s, argv)
	if err != nil {
		t.Fatal(err)
	}
	return out.Code
}

// Defence for the class "the local gate passes from the test cache what CI fails": after a file
// is added to a directory the test lists, a stage with cache = false fails at once.
func TestAStageWithoutTheCacheSeesAFileAddedToAListedDirectory(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go tool")
	}
	t.Setenv("GOCACHE", t.TempDir())
	t.Setenv("GOFLAGS", "")
	root := shapeModule(t)
	no := false
	uncached := stage.Stage{Name: "shape", Phase: "runners", Says: "s", Fix: "f", Command: []string{"go", "test", "./rules/"}, Cache: &no}
	if code := run(t, root, uncached); code != 0 {
		t.Fatalf("first run: exit %d", code)
	}
	if err := os.WriteFile(filepath.Join(root, "listed", "new.go"), []byte("package listed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := run(t, root, uncached); code == 0 {
		t.Error("cache = false passed a tree its test rejects")
	}
}
