package cli_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// stageToml declares a detector stage; lines are further keys of the stage.
func stageToml(name string, lines ...string) string {
	keys := []string{
		"[[stage]]",
		"name = \"" + name + "\"",
		"phase = \"detectors\"",
		"says = \"Check the examples\"",
		"fix = \"Follow the finding\"",
	}
	return strings.Join(append(keys, lines...), "\n") + "\n\n"
}

const plainCommand = `command = ["example-check"]`

func TestDocsOnlyRunsTheBuiltInDocumentationChecksAndTheMarkedStage(t *testing.T) {
	config := stageToml("marked", plainCommand, "docs_only = true") + stageToml("plain", plainCommand)
	rec := &recorder{}
	code, _, errOut := runWith(rec, "--root", module(t, config), "run", "--docs-only")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	want := []string{"record", "suppression", "summary", "docs", "ci", "marked"}
	if !reflect.DeepEqual(rec.ran, want) {
		t.Errorf("ran %v, want %v", rec.ran, want)
	}
}

func TestDocsOnlyLeavesAStageThatIsNotMarkedOut(t *testing.T) {
	config := stageToml("marked", plainCommand, "docs_only = true") + stageToml("plain", plainCommand)
	rec := &recorder{}
	code, _, errOut := runWith(rec, "--root", module(t, config), "run", "--docs-only")
	if code != 0 || len(rec.ran) == 0 {
		t.Fatalf("exit %d, ran %v, stderr %q", code, rec.ran, errOut)
	}
	if slices.Contains(rec.ran, "plain") {
		t.Errorf("a stage that is not marked docs_only ran in a docs-only run: %v", rec.ran)
	}
}

func TestDocsOnlyRunsNothingBeyondTheBuiltInSetWhenNoStageIsMarked(t *testing.T) {
	rec := &recorder{}
	config := module(t, stageToml("plain", plainCommand))
	code, _, errOut := runWith(rec, "--root", config, "run", "--docs-only")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	want := []string{"record", "suppression", "summary", "docs", "ci"}
	if !reflect.DeepEqual(rec.ran, want) {
		t.Errorf("ran %v, want %v", rec.ran, want)
	}
}

func TestDocsOnlyRefusesTheFlagsThatPickTheSetThemselves(t *testing.T) {
	for _, other := range [][]string{{"-t", "docs"}, {"--changed"}} {
		rec := &recorder{}
		args := append([]string{"--root", module(t, ""), "run", "--docs-only"}, other...)
		code, out, errOut := runWith(rec, args...)
		if code != 2 || out != "" || len(rec.ran) != 0 {
			t.Errorf("%v: exit %d, stdout %q, ran %v; want exit 2, no stdout, nothing run",
				other, code, out, rec.ran)
		}
		for _, want := range []string{"--docs-only", "cannot be combined with", other[0]} {
			if !strings.Contains(errOut, want) {
				t.Errorf("%v: stderr %q lacks %q", other, errOut, want)
			}
		}
	}
}

func TestAMarkedStageThatTakesFilesIsAConfigurationErrorNamingTheStage(t *testing.T) {
	filesCommand := `command = ["example-check", "{files}"]`
	selects := `files = ["*.md"]`
	for name, config := range map[string]string{
		"command": stageToml("needsfiles", filesCommand, selects, "docs_only = true"),
		"files_command": stageToml("needsfiles", plainCommand,
			`files_command = ["example-check", "{files}"]`, selects, "docs_only = true"),
	} {
		code, _, errOut := run("--root", module(t, config), "tools")
		if code != 2 {
			t.Errorf("%s: exit %d, want 2; stderr %q", name, code, errOut)
		}
		for _, want := range []string{"stage `needsfiles`", "docs_only", "{files}"} {
			if !strings.Contains(errOut, want) {
				t.Errorf("%s: stderr %q lacks %q", name, errOut, want)
			}
		}
	}
}
