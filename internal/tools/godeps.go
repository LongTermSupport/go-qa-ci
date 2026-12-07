package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/godeps"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// runGoDeps holds each Go module's go.mod to its dependency allowlist. The allowlist and go.mod are
// the project's, not a package's, so a diff-mode run does not narrow it to packages; it still skips
// a module none of whose paths are in scope.
func (e Executor) runGoDeps() pipeline.Outcome {
	var findings []finding.Finding
	err := e.eachModuleInScope(func(module, dir string) error {
		found, err := e.goDepsOf(module, dir)
		findings = append(findings, found...)
		return err
	})
	if err != nil {
		return e.fail("%v", err)
	}
	return e.reportAll(findings)
}

// goDepsOf judges one module: its go.mod against the allowlist, then each keepout row.
func (e Executor) goDepsOf(module, dir string) ([]finding.Finding, error) {
	goModPath := path.Join(module, "go.mod")
	allowPath := path.Join(module, e.Ctx.Config.GoDeps.Allowlist)
	invalid := func(file, message string) []finding.Finding {
		return []finding.Finding{{Rule: builtin.GoDepsInvalid, Path: file, Message: message}}
	}
	goMod, err := readBeneath(dir, "go.mod")
	if err != nil {
		return invalid(goModPath, fmt.Sprintf("go.mod cannot be read: %v", err)), nil
	}
	text, err := readBeneath(dir, filepath.FromSlash(e.Ctx.Config.GoDeps.Allowlist))
	if errors.Is(err, fs.ErrNotExist) {
		return invalid(allowPath, fmt.Sprintf("no dependency allowlist at %s: create it listing every module go.mod requires, each with the reason it is needed (gqaci.godeps.invalid shows the format)", allowPath)), nil
	}
	if err != nil {
		return invalid(allowPath, fmt.Sprintf("the dependency allowlist cannot be read: %v", err)), nil
	}
	allow, err := godeps.Parse(string(text))
	if err != nil {
		return invalid(allowPath, err.Error()), nil
	}
	found, err := godeps.Judge(goMod, allow)
	if err != nil {
		return invalid(goModPath, err.Error()), nil
	}
	kept, err := godeps.Keepouts(context.Background(), dir, allow.Keepouts())
	if err != nil {
		return nil, fmt.Errorf("go-deps in %s: %w", displayModule(module), err)
	}
	var findings []finding.Finding
	for _, f := range append(found, kept...) {
		file := goModPath
		if f.Allowlist {
			file = allowPath
		}
		findings = append(findings, finding.Finding{Rule: f.Rule, Path: file, Message: f.Message, Line: f.Line})
	}
	return findings, nil
}

// readBeneath reads rel from inside dir, never from outside it; a missing file keeps fs.ErrNotExist.
func readBeneath(dir, rel string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	data, readErr := root.ReadFile(rel)
	if closeErr := root.Close(); readErr == nil && closeErr != nil {
		return nil, closeErr
	}
	return data, readErr
}
