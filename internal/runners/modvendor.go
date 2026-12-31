package runners

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	vendorDir  = "vendor"
	vendorList = vendorDir + "/modules.txt"
	// workspaceList starts the modules.txt `go work vendor` writes.
	workspaceList = "## workspace"
)

// vendorProblems compares dir's vendor/ with what go vendoring writes for the module in modDir,
// which holds the same source. The build compiles vendor/, while go mod verify reads only the
// module cache, so nothing else sees an edit there. A module that vendors nothing has no problem.
func vendorProblems(ctx context.Context, dir, modDir string) (problems []string, err error) {
	list, err := fs.ReadFile(os.DirFS(dir), vendorList)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", vendorList, err)
	}
	temp, err := os.MkdirTemp("", "go-qa-vendor-")
	if err != nil {
		return nil, fmt.Errorf("creating a directory to vendor into: %w", err)
	}
	defer func() {
		if removeErr := os.RemoveAll(temp); removeErr != nil && err == nil {
			err = fmt.Errorf("removing %s: %w", temp, removeErr)
		}
	}()
	fresh := filepath.Join(temp, vendorDir)
	command, env := "mod", []string{"GOWORK=off"}
	if bytes.HasPrefix(list, []byte(workspaceList)) {
		command, env = "work", nil
	}
	written, err := CaptureEnv(ctx, modDir, env, goBinary, command, "vendor", "-o", fresh)
	if err != nil {
		return nil, err
	}
	if written.Code != 0 {
		return nil, fmt.Errorf("go %s vendor failed: %s", command, strings.TrimSpace(written.Combined()))
	}
	differing, err := differingFiles(os.DirFS(filepath.Join(dir, vendorDir)), os.DirFS(fresh))
	if err != nil || len(differing) == 0 {
		return nil, err
	}
	return []string{fmt.Sprintf("vendor/ differs from what `go %s vendor` writes; run it and commit the result\n%s",
		command, strings.Join(differing, "\n"))}, nil
}

// WorkspaceVendor checks the vendor/ of the go.work in the directory workspace of root, where that
// directory is no module Mod or ModUsed is given. Given published (root's files that git would
// publish), go vendors from a copy of them.
func WorkspaceVendor(ctx context.Context, root, workspace string, published []string) (problems []string, err error) {
	sourceRoot := root
	if len(published) > 0 {
		copyDir, cleanup, copyErr := copyPublished(root, published)
		if copyErr != nil {
			return nil, copyErr
		}
		defer func() {
			if removeErr := cleanup(); removeErr != nil && err == nil {
				err = fmt.Errorf("removing %s: %w", copyDir, removeErr)
			}
		}()
		sourceRoot = copyDir
	}
	relative := filepath.FromSlash(workspace)
	left, err := leftByModVendor(os.DirFS(filepath.Join(root, relative)))
	if err != nil {
		return nil, err
	}
	if left {
		return []string{"vendor/ was not written by `go work vendor`; delete it, or run `go work vendor` and commit the result"}, nil
	}
	return vendorProblems(ctx, filepath.Join(root, relative), filepath.Join(sourceRoot, relative))
}

// leftByModVendor reports a vendor/ that `go mod vendor` wrote in a directory that is no longer a
// module, where go cannot run it again.
func leftByModVendor(dir fs.FS) (bool, error) {
	list, err := fs.ReadFile(dir, vendorList)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading %s: %w", vendorList, err)
	}
	if bytes.HasPrefix(list, []byte(workspaceList)) {
		return false, nil
	}
	_, err = fs.Stat(dir, "go.mod")
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading go.mod: %w", err)
	}
	return false, nil
}

// differingFiles names, under vendor/, every file that only one of the trees holds or that the two
// hold with different content.
func differingFiles(have, want fs.FS) ([]string, error) {
	wanted, err := treeFiles(want)
	if err != nil {
		return nil, err
	}
	found, err := treeFiles(have)
	if err != nil {
		return nil, err
	}
	var differing []string
	for name, content := range found {
		if other, ok := wanted[name]; !ok || other != content {
			differing = append(differing, path.Join(vendorDir, name))
		}
	}
	for name := range wanted {
		if _, ok := found[name]; !ok {
			differing = append(differing, path.Join(vendorDir, name))
		}
	}
	slices.Sort(differing)
	return differing, nil
}

// treeFiles is the content of every file of tree; what is not a regular file has a content no
// vendored file has.
func treeFiles(tree fs.FS) (map[string]string, error) {
	files := map[string]string{}
	err := fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, walkErr error) error {
		switch {
		case walkErr != nil:
			return walkErr
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			files[name] = "not a regular file: " + entry.Type().String()
			return nil
		}
		content, readErr := fs.ReadFile(tree, name)
		if readErr != nil {
			return fmt.Errorf("reading %s: %w", name, readErr)
		}
		files[name] = string(content)
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return files, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading a vendor tree: %w", err)
	}
	return files, nil
}
