package runners

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

const goBinary = "go"

// copyPublished copies the named files of dir (slash-separated, relative to dir) into a new
// temporary directory and returns it with the function that removes it.
func copyPublished(dir string, files []string) (copyDir string, cleanup func() error, err error) {
	source, err := os.OpenRoot(dir)
	if err != nil {
		return "", nil, fmt.Errorf("copying the published files of %s: %w", dir, err)
	}
	defer func() {
		if closeErr := source.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing %s: %w", dir, closeErr)
		}
	}()
	temp, err := os.MkdirTemp("", "go-qa-mod-")
	if err != nil {
		return "", nil, fmt.Errorf("creating a directory for the published files: %w", err)
	}
	cleanup = func() error { return os.RemoveAll(temp) }
	if err := copyAll(source, temp, files); err != nil {
		if removeErr := cleanup(); removeErr != nil {
			return "", nil, errors.Join(err, fmt.Errorf("removing %s: %w", temp, removeErr))
		}
		return "", nil, err
	}
	return temp, cleanup, nil
}

// copyAll copies every named file into the directory temp, which it never leaves: the copies are
// made through an os.Root, so a name cannot reach outside it.
func copyAll(source *os.Root, temp string, files []string) (err error) {
	target, err := os.OpenRoot(temp)
	if err != nil {
		return fmt.Errorf("opening %s: %w", temp, err)
	}
	defer func() {
		if closeErr := target.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("closing %s: %w", temp, closeErr)
		}
	}()
	for _, name := range files {
		if err := copyOne(source, target, name); err != nil {
			return err
		}
	}
	return nil
}

// copyOne copies one regular file; a name git lists but the work tree lacks (deleted, not yet
// removed from the index) or one that is not a regular file is left out.
func copyOne(source, target *os.Root, name string) error {
	info, err := source.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("reading %s: %w", name, err)
	case !info.Mode().IsRegular():
		return nil
	}
	data, err := source.ReadFile(name)
	if err != nil {
		return fmt.Errorf("reading %s: %w", name, err)
	}
	if err := target.MkdirAll(path.Dir(name), 0o750); err != nil {
		return fmt.Errorf("creating the directory of %s: %w", name, err)
	}
	if err := target.WriteFile(name, data, info.Mode().Perm()); err != nil {
		return fmt.Errorf("writing %s: %w", name, err)
	}
	return nil
}

// Mod checks the module in dir: go.mod and go.sum must be what `go mod tidy` would write, and the
// downloaded dependencies must match their recorded hashes. It returns one problem per failed
// check, each a complete message; an error means a check could not be run.
//
// Given published (the module's files, relative to dir, that git would publish), tidiness is
// judged on a copy of just those files: `go mod tidy` takes no package patterns and reads every
// directory of the module, so an ignored directory holding Go that no commit contains would
// otherwise change the verdict (issue 70). Verification stays in dir: it reads the module cache.
func Mod(ctx context.Context, dir string, published ...string) (problems []string, err error) {
	tidyDir := dir
	if len(published) > 0 {
		copyDir, cleanup, copyErr := copyPublished(dir, published)
		if copyErr != nil {
			return nil, copyErr
		}
		defer func() {
			if removeErr := cleanup(); removeErr != nil && err == nil {
				err = fmt.Errorf("removing %s: %w", copyDir, removeErr)
			}
		}()
		tidyDir = copyDir
	}
	tidy, err := Capture(ctx, tidyDir, goBinary, "mod", "tidy", "-diff")
	if err != nil {
		return nil, err
	}
	switch tidy.Code {
	case 0:
	case 1:
		if strings.TrimSpace(tidy.Stdout) == "" {
			return nil, fmt.Errorf("go mod tidy -diff failed: %s", strings.TrimSpace(tidy.Stderr))
		}
		problems = append(problems, "go.mod or go.sum is not tidy; run `go mod tidy` and commit the result\n"+strings.TrimSpace(tidy.Stdout))
	default:
		return nil, fmt.Errorf("go mod tidy -diff exited %d: %s", tidy.Code, strings.TrimSpace(tidy.Stderr))
	}
	// go cannot vendor from a go.mod that is not tidy, and failing there would lose that finding.
	if len(problems) == 0 {
		vendored, err := vendorProblems(ctx, dir, tidyDir)
		if err != nil {
			return nil, err
		}
		problems = append(problems, vendored...)
	}
	verify, err := Capture(ctx, dir, goBinary, "mod", "verify")
	if err != nil {
		return nil, err
	}
	if verify.Code != 0 {
		problems = append(problems, "go mod verify failed: a downloaded dependency does not match its recorded hash\n"+strings.TrimSpace(verify.Combined()))
	}
	return problems, nil
}
