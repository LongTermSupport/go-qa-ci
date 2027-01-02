package testreads_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
)

// checkLinked checks a project holding the files and the symbolic links, each link's name with
// what it holds. A project with a .gitignore is a git work tree.
func checkLinked(t *testing.T, body string, files, links map[string]string) []string {
	t.Helper()
	dir := project(t, testOf(body))
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range links {
		if err := os.Symlink(filepath.FromSlash(target), filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			t.Fatal(err)
		}
	}
	if _, ignoring := files[".gitignore"]; ignoring {
		if out, err := exec.CommandContext(context.Background(), "git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	result, err := testreads.Check(t.Context(), testreads.Options{Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml"})
	if err != nil {
		t.Fatal(err)
	}
	var messages []string
	for _, found := range result.Undeclared {
		messages = append(messages, found.Message)
	}
	return messages
}

// A literal that no file system can resolve names nothing of the project, whatever the error.
func TestAPathThatCannotBeResolvedNamesNothing(t *testing.T) {
	for name, row := range map[string]struct {
		written string
		links   map[string]string
	}{
		"a NUL byte":       {written: `../x\x00`},
		"a name too long":  {written: "../" + strings.Repeat("a", 300)},
		"a link to itself": {written: "../../scripts/loop", links: map[string]string{"scripts/loop": "loop"}},
	} {
		t.Run(name, func(t *testing.T) {
			// The other read of the test is still reported.
			got := checkLinked(t, "t.Log(\""+row.written+"\", \"../../scripts/x.bash\")", nil, row.links)
			if len(got) != 1 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// Neither a file outside the project nor one git ignores can change in a commit.
func TestALinkToWhatNoCommitHoldsIsNotReported(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "held")
	if err := os.WriteFile(outside, []byte("h\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, row := range map[string]struct {
		files  map[string]string
		target string
	}{
		"out of the project": {target: outside},
		"into an ignored file": {
			files:  map[string]string{".gitignore": "local/\n", "local/kept": "k\n"},
			target: "../local/kept",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := checkLinked(t, `t.Log("../../scripts/link")`, row.files, map[string]string{"scripts/link": row.target})
			if len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestATestdataDirectoryHoldingItsOwnEmbeddedFileIsNotReported(t *testing.T) {
	const embeds = "package reads\n\nimport _ \"embed\"\n\n// Held is a fixture.\n//go:embed testdata/held.txt\nvar Held string\n"
	got := checkLinked(t, `t.Log("../reads/testdata")`, map[string]string{"tests/reads/reads.go": embeds, "tests/reads/testdata/held.txt": "h\n"}, nil)
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// The package does run when the other files of the directory change, so the finding says which
// change it misses.
func TestTheFindingForAnotherPackagesEmbedSaysSo(t *testing.T) {
	const embeds = "package tests\n\nimport _ \"embed\"\n\n// Held is a fixture.\n//go:embed reads/testdata/held.txt\nvar Held string\n"
	got := checkLinked(t, `t.Log("../reads/testdata")`, map[string]string{"tests/all.go": embeds, "tests/reads/testdata/held.txt": "h\n"}, nil)
	if len(got) != 1 || !strings.Contains(got[0], "holds a file another package embeds") {
		t.Fatalf("got %v", got)
	}
}

// A restore at cleanup runs when the subtest ends, so its parent is back where it was.
func TestAHelperCalledInASubtestLeavesTheParentWhereItWas(t *testing.T) {
	const helper = "func inTemp(t *testing.T) {\n\told, _ := os.Getwd()\n\t_ = os.Chdir(t.TempDir())\n\tt.Cleanup(func() { _ = os.Chdir(old) })\n}\n\n"
	for name, row := range map[string]struct {
		body string
		want int
	}{
		"read in the parent":  {"t.Run(\"x\", func(t *testing.T) { inTemp(t) })\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))", 1},
		"read in the subtest": {"t.Run(\"x\", func(t *testing.T) {\n\t\tinTemp(t)\n\t\tdir, _ := os.Getwd()\n\t\tt.Log(filepath.Join(dir, \"a\"))\n\t})", 0},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(helper+"func TestX(t *testing.T) {\n\t"+row.body+"\n}")).Undeclared
			if len(got) != row.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}
