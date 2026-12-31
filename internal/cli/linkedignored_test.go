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
// log, so no tool is run over a tree with such a link.
func TestRunReadsNoIgnoredFileThroughALink(t *testing.T) {
	const quoted = "value-of-an-ignored-file"
	root := writeModule(t, map[string]string{
		".gitignore":    "local/\n",
		"p.go":          "// Package p is a fixture.\npackage p\n",
		"local/kept.go": "package p\n\nvar _ int = \"" + quoted + "\"\n",
	})
	if err := os.Symlink(filepath.Join("local", "kept.go"), filepath.Join(root, "linked.go")); err != nil {
		t.Fatal(err)
	}
	if out, err := osexec.CommandContext(context.Background(), "git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	code, stdout, stderr := goQA(t, "--root", root, "run", "-t", "build")
	if code != cli.ExitFailure || !strings.Contains(stderr, "linked.go") {
		t.Errorf("exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if strings.Contains(stdout+stderr, quoted) {
		t.Errorf("the ignored file is quoted:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
}
