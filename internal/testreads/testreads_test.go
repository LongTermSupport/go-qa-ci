package testreads_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/changed"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/testreads"
)

// project is a git module with files, whose package tests/reads has the test file source.
func project(t *testing.T, source string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":                    "module example.com/m\n\ngo 1.26\n",
		"leaf/leaf.go":              "package leaf\n",
		"leaf/testdata/golden":      "golden\n",
		"scripts/x.bash":            "exit 0\n",
		"tests/reads/reads_test.go": source,
	} {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := launchtest.Command(t, "git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// A project that is no git work tree has the same files to read as one that is.
func TestOutsideAGitWorkTreeTheFilesAreStillThere(t *testing.T) {
	dir := project(t, testOf(`t.Log("../../scripts/x.bash", "../../leaf/testdata/golden")`))
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	result, err := testreads.Check(t.Context(), testreads.Options{
		Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml",
		Reads: []changed.Read{{Files: []string{"scripts/*.bash"}, Packages: []string{"tests/reads"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Stale) != 0 || !slices.Equal(rules(result.Undeclared), []string{builtin.TestReadsUndeclared}) {
		t.Fatalf("stale %v, undeclared %v", result.Stale, result.Undeclared)
	}
}

// The declaration a finding names covers the file it names, whatever characters the name holds.
func TestTheNamedDeclarationMatchesAFileWithWildcardCharacters(t *testing.T) {
	dir := project(t, testOf(`t.Log("../../data/[id].json")`))
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "data", "[id].json"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := testreads.Options{Root: dir, Modules: []string{""}, ConfigFile: "qa/go-qa.toml"}
	found, err := testreads.Check(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Undeclared) != 1 || !strings.Contains(found.Undeclared[0].Message, `files = ["data/\\[id].json"]`) {
		t.Fatalf("got %v", found.Undeclared)
	}
	opts.Reads = []changed.Read{{Files: []string{`data/\[id].json`}, Packages: []string{"tests/reads"}}}
	declared, err := testreads.Check(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(declared.Undeclared) != 0 || len(declared.Stale) != 0 {
		t.Fatalf("got %v, stale %v", declared.Undeclared, declared.Stale)
	}
}

// checkWith is a check of the project with files added to it.
func checkWith(t *testing.T, source string, files map[string]string, reads ...changed.Read) testreads.Result {
	t.Helper()
	dir := project(t, source)
	for name, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := testreads.Check(t.Context(), testreads.Options{Root: dir, Modules: []string{""}, Reads: reads, ConfigFile: "qa/go-qa.toml"})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

// A change of these selects the package with no declaration, however the test writes their path.
func TestAFileAChangeAlreadySelectsIsNotReported(t *testing.T) {
	embedding := func(name string) string {
		return "package " + name + "\n\nimport _ \"embed\"\n\n//go:embed held.txt\nvar Held string\n"
	}
	for name, c := range map[string]struct {
		body    string
		imports []string
		files   map[string]string
	}{
		"its testdata":              {`t.Log("../reads/testdata/golden")`, nil, map[string]string{"tests/reads/testdata/golden": "g\n"}},
		"its testdata directory":    {`t.Log("../reads/testdata")`, nil, map[string]string{"tests/reads/testdata/golden": "g\n"}},
		"its embedded file":         {`t.Log("../reads/held.txt")`, nil, map[string]string{"tests/reads/reads.go": embedding("reads"), "tests/reads/held.txt": "h\n"}},
		"an import's embedded file": {`t.Log("../../leaf/held.txt")`, []string{"example.com/m/leaf"}, map[string]string{"leaf/leaf.go": embedding("leaf"), "leaf/held.txt": "h\n"}},
		"its header":                {`t.Log("../reads/x.h")`, nil, map[string]string{"tests/reads/x.h": "\n"}},
		"an import's header":        {`t.Log("../../leaf/x.h")`, []string{"example.com/m/leaf"}, map[string]string{"leaf/x.h": "\n"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := checkWith(t, testOf(c.body, c.imports...), c.files).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// Another file of the package's directory selects nothing when it changes.
func TestAFileInThePackageThatSelectsNothingIsReported(t *testing.T) {
	got := checkWith(t, testOf(`t.Log("../reads/x.json")`), map[string]string{"tests/reads/x.json": "{}\n"}).Undeclared
	if !slices.Equal(rules(got), []string{builtin.TestReadsUndeclared}) {
		t.Fatalf("got %v", got)
	}
}

func check(t *testing.T, source string, reads ...changed.Read) testreads.Result {
	t.Helper()
	result, err := testreads.Check(t.Context(), testreads.Options{
		Root: project(t, source), Modules: []string{""}, Reads: reads, ConfigFile: "qa/go-qa.toml",
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func testOf(body string, imports ...string) string {
	var out strings.Builder
	out.WriteString("package reads_test\n\nimport (\n\t\"testing\"\n")
	for _, path := range imports {
		out.WriteString("\t\"" + path + "\"\n")
	}
	out.WriteString(")\n\nfunc TestReads(t *testing.T) {\n\t" + body + "\n}\n")
	return out.String()
}

func rules(found []finding.Finding) []string {
	var ids []string
	for _, f := range found {
		ids = append(ids, f.Rule)
	}
	return ids
}

func TestAPathThatLeavesThePackageIsReportedWithItsDeclaration(t *testing.T) {
	for name, c := range map[string]struct{ body, pattern string }{
		"literal":        {`t.Log("../../scripts/x.bash")`, `files = ["scripts/x.bash"]`},
		"join":           {`t.Log(filepath.Join("..", "..", "scripts", "x.bash"))`, `files = ["scripts/x.bash"]`},
		"join, partly":   {`t.Log(filepath.Join("..", "..", "scripts", t.Name()))`, `files = ["scripts/**"]`},
		"other testdata": {`t.Log("../../leaf/testdata/golden")`, `files = ["leaf/testdata/golden"]`},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, testOf(c.body, "path/filepath")).Undeclared
			if !slices.Equal(rules(got), []string{builtin.TestReadsUndeclared}) {
				t.Fatalf("got %v", got)
			}
			for _, want := range []string{c.pattern, `packages = ["tests/reads"]`, "qa/go-qa.toml"} {
				if !strings.Contains(got[0].Message, want) {
					t.Errorf("message lacks %q: %s", want, got[0].Message)
				}
			}
		})
	}
}

func TestAPathThatNeedsNoDeclarationIsNotReported(t *testing.T) {
	for name, body := range map[string]string{
		"a base above the package": `t.Log(filepath.Join("..", ".."))`,
		"no such file":             `t.Log("../../scripts/none.bash")`,
		"out of the project":       `t.Log("../../../x")`,
		"a file that widens":       `t.Log("../../go.mod")`,
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, testOf(body, "path/filepath")).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestADeclarationCoversItsPackagesAlone(t *testing.T) {
	source := testOf(`t.Log("../../scripts/x.bash")`)
	for name, c := range map[string]struct {
		read changed.Read
		want int
	}{
		"the file and the package": {changed.Read{Files: []string{"scripts/*.bash"}, Packages: []string{"tests/..."}}, 0},
		"another package":          {changed.Read{Files: []string{"scripts/*.bash"}, Packages: []string{"leaf"}}, 1},
		"another file":             {changed.Read{Files: []string{"leaf/**"}, Packages: []string{"tests/reads"}}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source, c.read).Undeclared; len(got) != c.want {
				t.Fatalf("got %v, want %d", got, c.want)
			}
		})
	}
}

func TestADeclarationThatNamesNothingIsStale(t *testing.T) {
	got := check(t, testOf(``), changed.Read{Files: []string{"none/**"}, Packages: []string{"nosuch"}}).Stale
	if !slices.Equal(rules(got), []string{builtin.TestReadsStale, builtin.TestReadsStale}) {
		t.Fatalf("got %v", got)
	}
}

// source is a test file of package reads_test with the declarations decls.
func source(decls string) string {
	return "package reads_test\n\nimport (\n\t\"os\"\n\t\"path/filepath\"\n\t\"runtime\"\n\t\"testing\"\n)\n\n" + decls + "\n"
}

// A base held by name, resolved in the package, makes a path like any written one.
func TestAPathOnABaseTheCheckCanFollowIsReported(t *testing.T) {
	for name, decls := range map[string]string{
		"a local variable": `func TestX(t *testing.T) { root := filepath.Join("..", ".."); t.Log(filepath.Join(root, "scripts", "x.bash")) }`,
		"a constant": `const root = "../.."

func TestX(t *testing.T) { t.Log(filepath.Join(root, "scripts", "x.bash")) }`,
		"a helper": `func repo(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestX(t *testing.T) { t.Log(filepath.Join(repo(t), "scripts", "x.bash")) }`,
		"joined by +": `func TestX(t *testing.T) { root := "../.."; t.Log(root + "/scripts/x.bash") }`,
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(decls)).Undeclared
			if !slices.ContainsFunc(got, func(f finding.Finding) bool { return strings.Contains(f.Message, `files = ["scripts/x.bash"]`) }) {
				t.Fatalf("got %v", got)
			}
		})
	}
}

const unfollowed = `func TestX(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Log(filepath.Join(dir, "a"), filepath.Join(dir, "b"))
}`

// A base found at run time cannot be followed: the package is reported once, until a declaration
// names it.
func TestABaseTheCheckCannotFollowIsReportedOncePerPackage(t *testing.T) {
	for name, decls := range map[string]string{
		"the working directory": unfollowed,
		"the caller's file": `func TestX(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	t.Log(filepath.Join(filepath.Dir(file), "a"), filepath.Join(filepath.Dir(file), "b"))
}`,
		"a search for go.mod": `func moduleRoot(t *testing.T) string {
	dir, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
}

func TestX(t *testing.T) { t.Log(filepath.Join(moduleRoot(t), "a")) }`,
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(decls)).Undeclared
			if !slices.Equal(rules(got), []string{builtin.TestReadsUndeclared}) || !strings.Contains(got[0].Message, "cannot follow") {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestADeclarationNamingThePackageAnswersForABaseNotFollowed(t *testing.T) {
	got := check(t, source(unfollowed), changed.Read{Files: []string{"**"}, Packages: []string{"tests/reads"}}).Undeclared
	if len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestABaseThatLeavesNothingToDeclareIsNotReported(t *testing.T) {
	for name, decls := range map[string]string{
		"a temporary directory":                    `func TestX(t *testing.T) { dir := t.TempDir(); t.Log(filepath.Join(dir, "scripts", "x.bash")) }`,
		"the working directory, joined to nothing": `func TestX(t *testing.T) { dir, _ := os.Getwd(); t.Chdir(dir) }`,
		"its own testdata":                         `func TestX(t *testing.T) { dir, _ := os.Getwd(); t.Log(filepath.Join(dir, "testdata", "x")) }`,
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(decls)).Undeclared
			if len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}
