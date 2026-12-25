package astgrep_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/astgrep"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
)

// These tests are about what the step looks at, not about what a rule finds. A step that passes
// a tree it did not look at is worse than one that fails: the pass is read as a judgement. Each
// test plants a file with a known violation and asks the step, over the whole project as the gate
// runs it, to report it.

const printlnViolation = "package p\n\nimport \"fmt\"\n\nfunc f() { fmt.Println(\"x\") }\n"

// A visible file and a hidden one hold the same violation, so a miss names its cause: the visible
// file is the control, and only the hidden one differs by the leading dot of its folder.
func TestAViolationUnderAHiddenDirectoryIsReportedLikeAVisibleOne(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{
		"visible/v.go": printlnViolation,
		".hidden/h.go": printlnViolation,
	})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	for _, want := range []string{"--> visible/v.go:", "--> .hidden/h.go:"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
}

// The folder above the project holds a .gitignore that matches everything below it, as an
// untracked scratch folder does, inside a repository. The project has no repository of its own;
// what is above it is not its ignore list. (Ignore files only apply under a repository, so the
// parent is marked as one.)
func TestAProjectUnderAParentThatIgnoresEverythingIsStillScanned(t *testing.T) {
	requireAstGrep(t)
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, ".gitignore"), []byte("*\n!.gitignore\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := projectIn(t, filepath.Join(parent, "module"), map[string]string{"p/p.go": printlnViolation})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "--> p/p.go:") {
		t.Errorf("the violation under a parent-ignored folder was not reported: %+v\n%s", outcome, stderr)
	}
}

// Whatever the next cause is, a run that scanned no file of a tree that has source files must not
// pass: here the project's own ignore file matches every file, which the step honours, so the
// refusal is what is left to say that nothing was judged.
func TestAScanOfNoFileOfATreeWithSourceFilesIsRefusedNamingWhatItSaw(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{
		".git/HEAD":  "ref: refs/heads/main\n",
		".gitignore": "*\n!.gitignore\n",
		"p/p.go":     printlnViolation,
	})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed {
		t.Fatalf("a run that looked at no file passed: %+v\n%s", outcome, stderr)
	}
	for _, want := range []string{"scanned 0 files", root} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
}

// The checkout's own ignore file still applies to a hidden folder: reaching the files the step
// used to skip must not turn every ignore rule off, or a normal run is full of findings in
// folders the project excluded on purpose.
func TestAHiddenDirectoryTheCheckoutIgnoresStaysUnscanned(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{
		".git/HEAD":      "ref: refs/heads/main\n",
		".gitignore":     ".skipped/\n",
		"visible/v.go":   printlnViolation,
		".skipped/s.go":  printlnViolation,
		".included/i.go": printlnViolation,
	})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	for _, want := range []string{"--> visible/v.go:", "--> .included/i.go:"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, ".skipped/") {
		t.Errorf("the folder the checkout ignores was scanned:\n%s", stderr)
	}
}

// Reaching hidden folders must not reach the repository's own metadata folder.
func TestTheRepositoryMetadataDirectoryIsNeverScanned(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{
		".git/hooks/h.go": printlnViolation,
		"visible/v.go":    printlnViolation,
	})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "--> visible/v.go:") {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	if strings.Contains(stderr, ".git/") {
		t.Errorf("the metadata directory was scanned:\n%s", stderr)
	}
}

// A tree with no file of a language the rules cover has nothing to judge: no file scanned is a
// pass there, so the refusal above does not train authors to dodge the step.
func TestATreeWithNoSourceFilePassesWithNoFileScanned(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{"docs/README.md": "# notes\n"})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindPassed || stderr != "" {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

// A clone's own exclude file is per machine and untracked, so a run that honoured it would judge
// fewer files here than in CI. A file listed there is still scanned.
func TestAFileTheClonesOwnExcludeFileListsIsStillScanned(t *testing.T) {
	requireAstGrep(t)
	root := project(t, map[string]string{
		".git/info/exclude": "local/\n",
		"visible/v.go":      printlnViolation,
		"local/l.go":        printlnViolation,
	})
	outcome, stderr := detect(t, root, config.Default(), astgrep.Pack{})
	if outcome.Kind != pipeline.KindFailed {
		t.Fatalf("got %+v\n%s", outcome, stderr)
	}
	for _, want := range []string{"--> visible/v.go:", "--> local/l.go:"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
}
