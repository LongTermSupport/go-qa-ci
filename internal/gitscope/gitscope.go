// Package gitscope tells go-qa what git leaves out of a project, so a stage never judges a file no
// commit contains (a downloaded Go distribution, scratch code under an ignored directory;
// issue 70). Every answer is relative to the directory asked and slash-separated. Outside a git
// work tree nothing is ignored; a missing git is an error, never a reason to judge ignored files.
package gitscope

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/gitenv"
	"github.com/LongTermSupport/go-qa-ci/internal/launch"
)

// IgnoredGo lists the git-ignored Go source files under dir.
func IgnoredGo(ctx context.Context, dir string) ([]string, error) {
	return lsFiles(ctx, dir, "--others", "--ignored", "--exclude-standard", "--", "*.go")
}

// Ignored lists the git-ignored entries under dir, a wholly ignored directory as one entry with a
// trailing slash.
func Ignored(ctx context.Context, dir string) ([]string, error) {
	return lsFiles(ctx, dir, "--others", "--ignored", "--exclude-standard", "--directory")
}

// GoFiles lists the Go source files git would publish under dir: tracked, or untracked and not
// ignored.
func GoFiles(ctx context.Context, dir string) ([]string, error) {
	return lsFiles(ctx, dir, "--cached", "--others", "--exclude-standard", "--", "*.go")
}

// Files lists every file git would publish under dir: tracked, or untracked and not ignored.
func Files(ctx context.Context, dir string) ([]string, error) {
	return lsFiles(ctx, dir, "--cached", "--others", "--exclude-standard")
}

// Under reports whether name is one of the entries or inside a directory entry.
func Under(name string, entries []string) bool {
	for _, entry := range entries {
		if name == entry || name+"/" == entry || (strings.HasSuffix(entry, "/") && strings.HasPrefix(name, entry)) {
			return true
		}
	}
	return false
}

func lsFiles(ctx context.Context, dir string, args ...string) ([]string, error) {
	inside, err := insideWorkTree(ctx, dir)
	if err != nil || !inside {
		return nil, err
	}
	out, err := git(ctx, dir, append([]string{"ls-files", "-z"}, args...)...)
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range strings.SplitSeq(out, "\x00") {
		if name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func insideWorkTree(ctx context.Context, dir string) (bool, error) {
	out, err := git(ctx, dir, "rev-parse", "--is-inside-work-tree")
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return strings.TrimSpace(out) == "true", nil
	case errors.As(err, &exitErr):
		return false, nil
	default:
		return false, err
	}
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd, err := launch.Command(ctx, "git", args...)
	if err != nil {
		return "", fmt.Errorf("git: %w; it is needed to leave out what .gitignore ignores", err)
	}
	cmd.Dir = dir
	cmd.Env = gitenv.Environ()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s in %s: %w", args[0], dir, err)
	}
	return string(out), nil
}
