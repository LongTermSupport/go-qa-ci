package testreads_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
)

// A change to the file a link leads to changes what the test reads, so that file is what is
// declared.
func TestAWrittenPathThroughASymbolicLinkIsReportedAtWhatItLeadsTo(t *testing.T) {
	for name, row := range map[string]struct {
		// link is the symbolic link's name, and target what it holds.
		link, target, written string
	}{
		"a linked file":                   {"scripts/link.bash", "x.bash", "../../scripts/link.bash"},
		"a linked directory":              {"shared", "scripts", "../../shared/x.bash"},
		"a link in its own testdata away": {"tests/reads/testdata/x", "../../../scripts/x.bash", "../reads/testdata/x"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t, testOf("t.Log(\""+row.written+"\")"))
			link := filepath.Join(dir, filepath.FromSlash(row.link))
			if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.FromSlash(row.target), link); err != nil {
				t.Fatal(err)
			}
			opts := testreads.Options{Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml"}
			result, err := testreads.Check(t.Context(), opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := result.Undeclared; len(got) != 1 || !strings.Contains(got[0].Message, `files = ["scripts/x.bash"]`) {
				t.Fatalf("got %v", got)
			}
			opts.Reads = []changed.Read{{Files: []string{"scripts/x.bash"}, Packages: []string{"tests/reads"}}}
			if result, err = testreads.Check(t.Context(), opts); err != nil || len(result.Undeclared) != 0 {
				t.Fatalf("declared: got %v, %v", result.Undeclared, err)
			}
		})
	}
}

// A change to a file another package embeds runs that package, not the testdata's owner.
func TestATestdataDirectoryHoldingAnotherPackagesEmbeddedFileIsReported(t *testing.T) {
	const embeds = "package tests\n\nimport _ \"embed\"\n\n// Held is a fixture.\n//go:embed reads/testdata/held.txt\nvar Held string\n"
	got := checkWith(t, testOf(`t.Log("../reads/testdata")`), map[string]string{"tests/all.go": embeds, "tests/reads/testdata/held.txt": "h\n"}).Undeclared
	if len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}
