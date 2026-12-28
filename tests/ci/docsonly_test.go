package ci_test

import (
	"strings"
	"testing"
)

// The tools of a docs-only run are chosen by go-qa itself: a workflow that listed them would leave
// a project stage no way into that run.
func TestNoWorkflowListsTheToolsOfADocsOnlyRunItself(t *testing.T) {
	for _, name := range []string{"reusable-go-qa.yml", "ci.yml"} {
		text := readRepoFile(t, ".github", "workflows", name)
		for i, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "-t record") {
				t.Errorf("%s:%d lists the tools of a docs-only run: %s", name, i+1, strings.TrimSpace(line))
			}
		}
		if !strings.Contains(text, "--docs-only") {
			t.Errorf("%s does not run go-qa with --docs-only for a docs-only change", name)
		}
	}
}
