package ci_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

// namesADocsOnlyTool reports whether a workflow line passes one of the tools of a docs-only run
// behind -t, whichever of them and in whichever order.
func namesADocsOnlyTool(line string) bool {
	quoted := make([]string, 0, len(tools.DocsOnly()))
	for _, name := range tools.DocsOnly() {
		quoted = append(quoted, regexp.QuoteMeta(name))
	}
	list := regexp.MustCompile(`(go-qa|COMMAND)\b.*\s-t\s+(` + strings.Join(quoted, "|") + `)\b`)
	return list.MatchString(line)
}

// commandLine is a command as the shell reads it: lines continued with a backslash joined, and the
// number of the line it starts on.
type commandLine struct {
	text string
	at   int
}

func commandLines(text string) []commandLine {
	var out []commandLine
	var open *commandLine
	for i, line := range strings.Split(text, "\n") {
		if open == nil {
			out = append(out, commandLine{text: line, at: i + 1})
			open = &out[len(out)-1]
		} else {
			open.text += " " + strings.TrimSpace(line)
		}
		if !strings.HasSuffix(open.text, "\x00") {
			open = nil
			continue
		}
		open.text = strings.TrimSuffix(open.text, `\`)
	}
	return out
}

// The tools of a docs-only run are chosen by go-qa itself: a workflow that listed them would leave
// a project stage no way into that run.
func TestNoWorkflowListsTheToolsOfADocsOnlyRunItself(t *testing.T) {
	for _, name := range []string{"reusable-go-qa.yml", "ci.yml"} {
		text := readRepoFile(t, ".github", "workflows", name)
		for _, command := range commandLines(text) {
			if namesADocsOnlyTool(command.text) {
				t.Errorf("%s:%d lists the tools of a docs-only run: %s",
					name, command.at, strings.TrimSpace(command.text))
			}
		}
		if !strings.Contains(text, "--docs-only") {
			t.Errorf("%s does not run go-qa with --docs-only for a docs-only change", name)
		}
	}
}

func TestTheListCheckSeesEveryToolOfTheSetBehindDashT(t *testing.T) {
	named := []string{
		"go-qa run --ci -t record -t suppression -t summary -t docs -t ci",
		`COMMAND="${COMMAND} -t docs -t ci"`,
		"go-qa run --ci -t summary",
	}
	notNamed := []string{
		"go-qa run --ci --docs-only",
		"go-qa run --ci -t build --changed --base main",
		"go-qa run --ci",
		`mapfile -t docs < <(printf '%s\n' "${docs_paths}")`,
	}
	for _, line := range named {
		if !namesADocsOnlyTool(line) {
			t.Errorf("the list check missed %q", line)
		}
	}
	continued := commandLines("go-qa run --ci \\\n  -t record \\\n  -t docs\nnext line\n")
	if len(continued) != 3 || continued[0].at != 1 || !namesADocsOnlyTool(continued[0].text) {
		t.Errorf("a command continued with a backslash is not read as one: %+v", continued)
	}
	for _, line := range notNamed {
		if namesADocsOnlyTool(line) {
			t.Errorf("the list check flagged %q", line)
		}
	}
}
