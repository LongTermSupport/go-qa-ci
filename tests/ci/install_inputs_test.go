package ci_test

import (
	"fmt"
	"strings"
	"testing"
)

// A test stage that needs Python or an apt package gets it from an input of the reusable go-qa
// workflow. Both default to empty, so a caller that does not set them changes nothing, and each
// install step runs only when its input is not empty.
func TestTheGoQaWorkflowInstallsPythonAndPackagesOnlyWhenAsked(t *testing.T) {
	w := readReusable(t, "reusable-go-qa.yml")
	for _, name := range []string{"setup-python", "apt-packages"} {
		in, ok := w.On.WorkflowCall.Inputs[name].(map[string]any)
		if !ok {
			t.Errorf("reusable-go-qa.yml has no %s input", name)
			continue
		}
		if in["type"] != "string" || in["default"] != "" {
			t.Errorf("the %s input must be a string defaulting to empty, not %v", name, in)
		}
	}

	conditions := map[string]string{}
	for _, s := range w.Jobs["go-qa"].Steps {
		if strings.Contains(s.Uses, "actions/setup-python@") {
			conditions["setup-python"] = fmt.Sprint(s.If)
		}
		if strings.Contains(s.Run, "apt-get install") {
			conditions["apt-packages"] = fmt.Sprint(s.If)
		}
	}
	for name, want := range map[string]string{"setup-python": "inputs.setup-python != ''", "apt-packages": "inputs.apt-packages != ''"} {
		got, ok := conditions[name]
		if !ok {
			t.Errorf("the go-qa job has no step that installs for %s", name)
			continue
		}
		if !strings.Contains(got, want) {
			t.Errorf("the step for %s runs on %q, want a condition containing %q", name, got, want)
		}
	}
}
