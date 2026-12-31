package cli_test

import (
	"context"
	"os"
	osexec "os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/cli"
)

// A file git ignores is in no commit, and a tool that reads it through a link quotes it into the
// log, so no tool is run over a tree with such a link. The same holds for a file below .git.
func TestRunReadsNoIgnoredFileThroughALink(t *testing.T) {
	const quoted = "value-of-an-ignored-file"
	for name, c := range map[string]struct {
		files        map[string]string
		link, target string
		// inGitDir is written at target once the repository exists.
		inGitDir string
	}{
		"a Go file": {
			files: map[string]string{"local/kept.go": "package p\n\nvar _ int = \"" + quoted + "\"\n"},
			link:  "linked.go", target: "local/kept.go",
		},
		"the go.mod of a module below the root": {
			files: map[string]string{
				"local/kept":    "module example.com/sub\n\n" + quoted + "\n",
				"sub/p.go":      "// Package p is a fixture.\npackage p\n",
				"qa/go-qa.toml": "modules = [\".\", \"sub\"]\n",
			},
			link: "sub/go.mod", target: "../local/kept",
		},
		// Where file names are matched without case, this spelling is .git itself.
		"a Go file kept below .GIT": {
			files: map[string]string{".GIT/kept.go": "package p\n\nvar _ int = \"" + quoted + "\"\n"},
			link:  "linked.go", target: ".GIT/kept.go",
		},
		"a Go file kept below .git": {
			files: map[string]string{},
			link:  "linked.go", target: ".git/kept.go",
			inGitDir: "package p\n\nvar _ int = \"" + quoted + "\"\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			c.files[".gitignore"] = "local/\n"
			c.files["p.go"] = "// Package p is a fixture.\npackage p\n"
			root := writeModule(t, c.files)
			if err := os.Symlink(filepath.FromSlash(c.target), filepath.Join(root, c.link)); err != nil {
				t.Fatal(err)
			}
			if out, err := osexec.CommandContext(context.Background(), "git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
				t.Fatalf("git init: %v\n%s", err, out)
			}
			if c.inGitDir != "" {
				if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(c.target)), []byte(c.inGitDir), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code, stdout, stderr := goQA(t, "--root", root, "run", "-t", "build")
			if code != cli.ExitFailure || !strings.Contains(stderr, c.link) {
				t.Errorf("exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if strings.Contains(stdout+stderr, quoted) {
				t.Errorf("the ignored file is quoted:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
			}
		})
	}
}
