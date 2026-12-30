package runners

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const untidy = "go.mod or go.sum is not tidy; run `go mod tidy` and commit the result\n"

// ModUsed checks the module in the directory module of root, one a go.work uses, as Mod does,
// except that it may import the workspace's other modules (siblings, their module paths) with no
// replace directive. go mod tidy ignores go.work and fails on such an import; where nothing else
// fails to load, go.mod must be what `go mod tidy -e` would write. Every failure is a problem.
//
// Given published (root's files that git would publish), tidiness is judged on a copy of them: the
// whole of root, as the module's replace directives may name directories beside it.
func ModUsed(ctx context.Context, root, module string, siblings, published []string) (problems []string, err error) {
	tidyRoot := root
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
		tidyRoot = copyDir
	}
	problem, err := tidyUsed(ctx, filepath.Join(tidyRoot, filepath.FromSlash(module)), siblings)
	if err != nil {
		return nil, err
	}
	if problem != "" {
		problems = append(problems, problem)
	}
	verify, err := Capture(ctx, filepath.Join(root, filepath.FromSlash(module)), goBinary, "mod", "verify")
	if err != nil {
		return nil, err
	}
	if verify.Code != 0 {
		problems = append(problems, "go mod verify failed: a downloaded dependency does not match its recorded hash\n"+strings.TrimSpace(verify.Combined()))
	}
	return problems, nil
}

// tidyUsed is the problem with the go.mod or go.sum in dir, or "" where there is none.
func tidyUsed(ctx context.Context, dir string, siblings []string) (string, error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("go.work uses a module that git would not publish: %w", err)
	}
	strict, err := Capture(ctx, dir, goBinary, "mod", "tidy", "-diff")
	if err != nil {
		return "", err
	}
	if strict.Code == 0 {
		return "", nil
	}
	if diff := strings.TrimSpace(strict.Stdout); diff != "" {
		return untidy + diff, nil
	}
	lenient, err := Capture(ctx, dir, goBinary, "mod", "tidy", "-e", "-diff")
	if err != nil {
		return "", err
	}
	diff := strings.TrimSpace(lenient.Stdout)
	switch {
	case !onlySiblingsUnresolved(lenient.Stderr, siblings) || lenient.Code != 0 && diff == "":
		return "go mod tidy failed\n" + strings.TrimSpace(strict.Stderr), nil
	case diff != "":
		return untidy + diff, nil
	default:
		return "", nil
	}
}

// onlySiblingsUnresolved reports whether every load error go mod tidy printed is for a package of a
// sibling module. An error is a tab-indented "package: reason" line under a "go: ... imports" or
// "tested by" chain; any other "go:" line but its progress notes is an error of another kind.
func onlySiblingsUnresolved(stderr string, siblings []string) bool {
	found := false
	for line := range strings.Lines(stderr) {
		line = strings.TrimRight(line, "\n")
		if text, isGo := strings.CutPrefix(line, "go: "); isGo {
			if !goProgress(text) {
				return false
			}
			continue
		}
		indented, isIndented := strings.CutPrefix(line, "\t")
		pkg, _, isError := strings.Cut(indented, ": ")
		if !isIndented || !isError || strings.ContainsAny(pkg, " \t") {
			continue
		}
		if !slices.ContainsFunc(siblings, func(s string) bool { return pkg == s || strings.HasPrefix(pkg, s+"/") }) {
			return false
		}
		found = true
	}
	return found
}

// goProgress reports whether the text of a "go:" line is a progress note or the head of an import
// chain.
func goProgress(text string) bool {
	return strings.HasSuffix(text, " imports") || strings.HasSuffix(text, " tested by") ||
		strings.HasPrefix(text, "downloading ") || strings.HasPrefix(text, "found ") ||
		strings.HasPrefix(text, "finding module for package ")
}
