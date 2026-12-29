package tools

import (
	"github.com/LongTermSupport/go-qa-ci/internal/ci"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// runCI reads the project's CI workflows for the defects that make Go redo work whose inputs did
// not change, and for places that name different go-qa-ci commits. Every line of what the pin scan
// did not check is printed, and the findings of both scans are reported with one outcome. The
// workflows are the project's, not a package's, so a diff-mode run does not narrow it.
func (e Executor) runCI() pipeline.Outcome {
	findings, err := ci.Scan(e.Ctx.Root, ci.Options{Modules: e.Ctx.Config.Modules})
	if err != nil {
		return e.fail("%v", err)
	}
	pinFindings, notChecked, err := ci.ScanPins(e.Ctx.Root)
	if err != nil {
		return e.fail("%v", err)
	}
	for _, line := range notChecked {
		if outcome, failed := e.report("%s", line); failed {
			return outcome
		}
	}
	if len(findings) == 0 {
		findings = pinFindings
	}
	return e.reportAll(findings)
}
