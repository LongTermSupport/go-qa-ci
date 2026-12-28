package cli_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestAStageThatIsFullOnlyAndDocsOnlyIsAConfigurationErrorNamingTheStage(t *testing.T) {
	config := stageToml("both", plainCommand, `when = "full"`, "docs_only = true")
	code, _, errOut := run("--root", module(t, config), "tools")
	if code != 2 {
		t.Errorf("exit %d, want 2; stderr %q", code, errOut)
	}
	for _, want := range []string{"stage `both`", "docs_only", "when"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q lacks %q", errOut, want)
		}
	}
}

// The mark adds a run for documentation-only changes and changes no other run. These two hold the
// stage to what an unmarked one does; they are red today only because the key is unknown.
func TestAMarkedStageRunsInAFullRunAsAnUnmarkedOneDoes(t *testing.T) {
	marked := runStageNames(t, module(t, stageToml("ex", plainCommand, "docs_only = true")), "run")
	plain := runStageNames(t, module(t, stageToml("ex", plainCommand)), "run")
	if !slices.Contains(plain, "ex") || !reflect.DeepEqual(marked, plain) {
		t.Errorf("a marked stage ran %v in a full run, an unmarked one %v", marked, plain)
	}
}

func TestAMarkedStageRunsInADiffRunAsAnUnmarkedOneDoes(t *testing.T) {
	t.Setenv("CI", "")
	markedRoot := changedModule(t, stageToml("ex", plainCommand, "docs_only = true"))
	plainRoot := changedModule(t, stageToml("ex", plainCommand))
	marked := runStageNames(t, markedRoot, "run", "--changed")
	plain := runStageNames(t, plainRoot, "run", "--changed")
	if !slices.Contains(plain, "ex") || !reflect.DeepEqual(marked, plain) {
		t.Errorf("a marked stage ran %v in a diff run, an unmarked one %v", marked, plain)
	}
}

// runStageNames is the steps a run of the module executes.
func runStageNames(t *testing.T, root string, args ...string) []string {
	t.Helper()
	rec := &recorder{}
	code, _, errOut := runWith(rec, append([]string{"--root", root}, args...)...)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	return rec.ran
}

// changedModule is a committed module with the given configuration and one changed file.
func changedModule(t *testing.T, config string) string {
	t.Helper()
	dir := module(t, config)
	writeIn(t, dir, "leaf/leaf.go", "package leaf\n\nfunc Leaf() int { return 1 }\n")
	gitIn(t, dir, "init")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-m", "initial")
	writeIn(t, dir, "leaf/leaf.go", "package leaf\n\nfunc Leaf() int { return 2 }\n")
	return dir
}
