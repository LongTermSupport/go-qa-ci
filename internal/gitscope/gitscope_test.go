package gitscope_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

func tree(t *testing.T, files map[string]string, repo bool) string {
	t.Helper()
	root := t.TempDir()
	files[".gitignore"] = "untracked/\n"
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if repo {
		cmd := launchtest.Command(t, "git", "-c", "init.defaultBranch=main", "init", "-q")
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	return root
}

func TestIgnoredGoNamesTheIgnoredGoFilesOnly(t *testing.T) {
	root := tree(t, map[string]string{"p/p.go": "package p\n", "untracked/d/x.go": "package x\n", "untracked/notes.txt": "n\n"}, true)
	got, err := gitscope.IgnoredGo(context.Background(), root)
	if err != nil || !slices.Equal(got, []string{"untracked/d/x.go"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestIgnoredGoIsNothingOutsideAWorkTree(t *testing.T) {
	root := tree(t, map[string]string{"untracked/d/x.go": "package x\n"}, false)
	got, err := gitscope.IgnoredGo(context.Background(), root)
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestIgnoredNamesADirectoryOnceAndUnderFindsItsFiles(t *testing.T) {
	root := tree(t, map[string]string{"p/p.go": "package p\n", "untracked/d/x.go": "package x\n", "untracked/d/y.go": "package x\n"}, true)
	got, err := gitscope.Ignored(context.Background(), root)
	if err != nil || !slices.Equal(got, []string{"untracked/"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if !gitscope.Under("untracked/d/x.go", got) || !gitscope.Under("untracked", got) || gitscope.Under("p/p.go", got) || gitscope.Under("untracked2/x.go", got) {
		t.Errorf("Under is wrong for %v", got)
	}
}

func TestGoFilesAreWhatGitWouldPublish(t *testing.T) {
	root := tree(t, map[string]string{"p/p.go": "package p\n", "q/q_test.go": "package q\n", "untracked/d/x.go": "package x\n", "p/readme.md": "r\n"}, true)
	got, err := gitscope.GoFiles(context.Background(), root)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"p/p.go", "q/q_test.go"}) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestFilesAreEveryFileGitWouldPublish(t *testing.T) {
	root := tree(t, map[string]string{"go.mod": "module m\n", "p/p.go": "package p\n", "p/testdata/x.txt": "x\n", "untracked/d/x.go": "package x\n"}, true)
	got, err := gitscope.Files(context.Background(), root)
	slices.Sort(got)
	want := []string{".gitignore", "go.mod", "p/p.go", "p/testdata/x.txt"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("got %v, %v want %v", got, err, want)
	}
}
