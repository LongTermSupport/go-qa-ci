package tools_test

import (
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

const runtimeBaseTest = "package p\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"testing\"\n)\n\nfunc TestX(t *testing.T) {\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))\n}\n"

// A declaration that answers for a base found at run time is a list kept by hand, and the step
// says which packages rest on one.
func TestAnalyzersNamesThePackagesThatRestOnAHandKeptDeclaration(t *testing.T) {
	t.Parallel()
	root := fixture(t, map[string]string{"p/p.go": cleanSource, "p/p_test.go": runtimeBaseTest, "data/x.txt": "x\n"})
	cfg := config.Default()
	cfg.Test.Reads = []config.TestRead{{Files: []string{"data/**"}, Packages: []string{"p"}}}
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "analyzers")
	want := "note[testreads]: p: a path built on os.Getwd is answered by a hand-kept declaration only, which this check cannot tell is complete: files = [\"data/**\"]\n"
	if outcome.Kind != pipeline.KindPassed || !strings.Contains(stderr, want) {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

// A declaration of paths the check reads for itself rests on nothing kept by hand.
func TestAnalyzersSaysNothingOfADeclarationItCanCheck(t *testing.T) {
	t.Parallel()
	root := fixture(t, map[string]string{
		"p/p.go":      cleanSource,
		"p/p_test.go": "package p\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { t.Log(\"../data/x.txt\") }\n",
		"data/x.txt":  "x\n",
	})
	cfg := config.Default()
	cfg.Test.Reads = []config.TestRead{{Files: []string{"data/**"}, Packages: []string{"p"}}}
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "analyzers")
	if outcome.Kind != pipeline.KindPassed || stderr != "" {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

// A narrowed run's summary carries the note, so the step does not say it a second time.
func TestAnalyzersLeavesTheNoteToTheSummaryOfANarrowedRun(t *testing.T) {
	t.Parallel()
	root := fixture(t, map[string]string{"p/p.go": cleanSource, "p/p_test.go": runtimeBaseTest, "data/x.txt": "x\n"})
	cfg := config.Default()
	cfg.Test.Reads = []config.TestRead{{Files: []string{"data/**"}, Packages: []string{"p"}}}
	plan := &changed.Plan{Packages: map[string][]string{"": {"./p"}}}
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg, Diff: plan}, "analyzers")
	if outcome.Kind != pipeline.KindPassed || strings.Contains(stderr, "note[testreads]") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}

func TestAnalyzersNamesAHandKeptPackageOfAFurtherModule(t *testing.T) {
	t.Parallel()
	root := fixture(t, map[string]string{
		"p/p.go":             cleanSource,
		"nested/go.mod":      "module example.com/nested\n\ngo 1.26\n",
		"nested/n/p.go":      cleanSource,
		"nested/n/p_test.go": runtimeBaseTest,
		"data/x.txt":         "x\n",
	})
	cfg := config.Default()
	cfg.Modules = []string{"nested"}
	cfg.Test.Reads = []config.TestRead{{Files: []string{"data/**"}, Packages: []string{"nested/n"}}}
	outcome, stderr := runStep(t, tools.Context{Root: root, Config: cfg}, "analyzers")
	if outcome.Kind != pipeline.KindPassed || !strings.Contains(stderr, "note[testreads]: nested/n: ") {
		t.Errorf("got %+v\n%s", outcome, stderr)
	}
}
