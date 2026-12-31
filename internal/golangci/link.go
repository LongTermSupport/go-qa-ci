package golangci

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
)

// RefuseLink fails when a configuration golangci-lint would discover in dir, a directory of the
// project, is a symbolic link that is absolute, leads out of the project or leads to a file git
// ignores. golangci-lint quotes what it cannot read, into the log, and none of those is a file a
// commit of the project holds.
func RefuseLink(ctx context.Context, project, dir string) error {
	for _, name := range projectConfigs {
		file := filepath.Join(dir, name)
		held, err := heldByProject(ctx, project, file)
		if err != nil {
			return fmt.Errorf("looking at %s: %w", file, err)
		}
		if !held {
			return fmt.Errorf("%s is a symbolic link that is absolute, leads out of the project or leads to a git-ignored file, so golangci-lint is not run over it", file)
		}
	}
	return nil
}

// heldByProject is false only for a link to something a commit of the project cannot hold. A file
// that is no link, or is not there, is not judged.
func heldByProject(ctx context.Context, project, file string) (bool, error) {
	info, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return err == nil, err
	}
	written, err := os.Readlink(file)
	if err != nil || filepath.IsAbs(written) {
		return false, err
	}
	target, err := filepath.EvalSymlinks(file)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	top, err := filepath.EvalSymlinks(project)
	if err != nil {
		return false, err
	}
	inside, err := filepath.Rel(top, target)
	// What is in a .git directory is git's own, and no commit holds it either.
	if err != nil || !filepath.IsLocal(inside) || slices.Contains(strings.Split(filepath.ToSlash(inside), "/"), ".git") {
		return false, err
	}
	ignored, err := gitscope.Ignored(ctx, project)
	if err != nil {
		return false, err
	}
	return !gitscope.Under(filepath.ToSlash(inside), ignored), nil
}
