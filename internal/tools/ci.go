package tools

import (
	"github.com/LongTermSupport/go-qa-ci/internal/ci"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// runCI reads the project's CI workflows for the defects that make Go redo work whose inputs did
// not change. The workflows are the project's, not a package's, so a diff-mode run does not narrow
// it.
func (e Executor) runCI() pipeline.Outcome {
	findings, err := ci.Scan(e.Ctx.Root, ci.Options{Modules: e.Ctx.Config.Modules})
	if err != nil {
		return e.fail("%v", err)
	}
	return e.reportAll(findings)
}
