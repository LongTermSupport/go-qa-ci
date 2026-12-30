package runners

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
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
	tidyDir := filepath.Join(tidyRoot, filepath.FromSlash(module))
	problem, tidyAlone, err := tidyUsed(ctx, tidyDir, siblings)
	if err != nil {
		return nil, err
	}
	if problem != "" {
		problems = append(problems, problem)
	}
	// go cannot vendor a module that does not load on its own.
	if tidyAlone {
		vendored, err := vendorProblems(ctx, filepath.Join(root, filepath.FromSlash(module)), tidyDir)
		if err != nil {
			return nil, err
		}
		problems = append(problems, vendored...)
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

// tidyUsed is the problem with the go.mod or go.sum in dir, or "" where there is none. alone reports
// that the module loads and is tidy without its siblings.
func tidyUsed(ctx context.Context, dir string, siblings []string) (problem string, alone bool, err error) {
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return "", false, fmt.Errorf("go.work uses a module that git would not publish: %w", err)
	}
	strict, err := Capture(ctx, dir, goBinary, "mod", "tidy", "-diff")
	if err != nil {
		return "", false, err
	}
	if strict.Code == 0 {
		return "", true, nil
	}
	if diff := strings.TrimSpace(strict.Stdout); diff != "" {
		return untidy + diff, false, nil
	}
	lenient, err := Capture(ctx, dir, goBinary, "mod", "tidy", "-e", "-diff")
	if err != nil {
		return "", false, err
	}
	diff := strings.TrimSpace(lenient.Stdout)
	goMod, err := fs.ReadFile(os.DirFS(dir), "go.mod")
	if err != nil {
		return "", false, fmt.Errorf("reading go.mod of %s: %w", dir, err)
	}
	switch {
	case !onlySiblingsUnresolved(lenient.Stderr, modfile.ModulePath(goMod), siblings) || lenient.Code != 0 && diff == "":
		return "go mod tidy failed\n" + strings.TrimSpace(strict.Stderr), false, nil
	case diff != "":
		return untidy + diff, false, nil
	default:
		return "", false, nil
	}
}

// onlySiblingsUnresolved reports whether every load error go mod tidy printed is for a package of a
// sibling module, and not of the module's own. An error is a "go: ... imports" or "tested by" head,
// more such lines indented by a tab, then a "package: reason" line; what follows that line is the
// reason going on. Any other "go:" line but a progress note is an error of another kind.
func onlySiblingsUnresolved(stderr, own string, siblings []string) bool {
	awaiting, found := false, false
	for line := range strings.Lines(stderr) {
		line = strings.TrimRight(line, "\n")
		if text, isGo := strings.CutPrefix(line, "go: "); isGo {
			switch {
			case chainLine(text) && !awaiting:
				awaiting = true
			case !goProgress(text):
				return false
			}
			continue
		}
		indented, isIndented := strings.CutPrefix(line, "\t")
		if !awaiting || !isIndented || chainLine(indented) {
			continue
		}
		pkg, _, isError := strings.Cut(indented, ": ")
		if !isError || !ofSibling(pkg, own, siblings) {
			return false
		}
		awaiting, found = false, true
	}
	return found && !awaiting
}

func chainLine(text string) bool {
	return strings.HasSuffix(text, " imports") || strings.HasSuffix(text, " tested by")
}

// goProgress reports whether the text of a "go:" line is a progress note.
func goProgress(text string) bool {
	return strings.HasPrefix(text, "downloading ") || strings.HasPrefix(text, "found ") ||
		strings.HasPrefix(text, "finding module for package ")
}

// ofSibling reports whether the module path that most closely contains pkg is a sibling's.
func ofSibling(pkg, own string, siblings []string) bool {
	closest := ""
	for _, module := range append(slices.Clone(siblings), own) {
		if (pkg == module || strings.HasPrefix(pkg, module+"/")) && len(module) > len(closest) {
			closest = module
		}
	}
	return closest != "" && closest != own
}
