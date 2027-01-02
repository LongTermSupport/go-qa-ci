package testreads_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
)

const (
	byGetwd = "func Root() string {\n\tdir, _ := os.Getwd()\n\treturn dir\n}\n"
	helpers = "package testhelp\n\nimport \"os\"\n\nconst Top = \"../..\"\n\n"
)

// usingHelp is a test of another package of the module, which imports testhelp.
func usingHelp(body string) string {
	return "package reads_test\n\nimport (\n\t\"path/filepath\"\n\t\"testing\"\n\n\t\"example.com/m/testhelp\"\n)\n\nfunc TestX(t *testing.T) { " + body + " }\n"
}

// A helper in another package of the module gives a base as one beside the test does.
func TestABaseFromAnotherPackageOfTheModule(t *testing.T) {
	files := map[string]string{"testhelp/root.go": helpers + byGetwd}
	for name, c := range map[string]struct{ body, want string }{
		"a function that finds it": {`t.Log(filepath.Join(testhelp.Root(), "a"))`, "cannot follow"},
		"a constant":               {`t.Log(filepath.Join(testhelp.Top, "scripts", "x.bash"))`, `files = ["scripts/x.bash"]`},
	} {
		t.Run(name, func(t *testing.T) {
			got := checkWith(t, usingHelp(c.body), files).Undeclared
			if !slices.Equal(rules(got), []string{builtin.TestReadsUndeclared}) || !strings.Contains(got[0].Message, c.want) {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestABaseSetOrFoundInOtherWaysIsSeen(t *testing.T) {
	const use = "\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(root(), \"a\")) }"
	const named = "\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(root, \"scripts\", \"x.bash\")) }"
	for name, c := range map[string]struct{ decls, want string }{
		"the finder passed as a value": {"func search(start func() (string, error)) string {\n\tdir, _ := start()\n\treturn dir\n}\n\nfunc root() string { return search(os.Getwd) }" + use, "cannot follow"},
		"a bare return":                {"func root() (dir string) {\n\tdir = filepath.Join(\"..\", \"..\")\n\treturn\n}\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(root(), \"scripts\", \"x.bash\")) }", `files = ["scripts/x.bash"]`},
		"set in TestMain":              {"var root string\n\nfunc TestMain(m *testing.M) {\n\troot = filepath.Join(\"..\", \"..\")\n\tm.Run()\n}" + named, `files = ["scripts/x.bash"]`},
		"set in init":                  {"var root string\n\nfunc init() { root, _ = os.Getwd() }" + named, "cannot follow"},
		"beside a field of its name":   {"func TestX(t *testing.T) {\n\troot := filepath.Join(\"..\", \"..\")\n\t_ = struct{ root string }{}\n\tt.Log(filepath.Join(root, \"scripts\", \"x.bash\"))\n}", `files = ["scripts/x.bash"]`},
		"added to":                     {"func TestX(t *testing.T) {\n\tbase := \"../..\"\n\tbase += \"/scripts\"\n\tt.Log(filepath.Join(base, \"x.bash\"))\n}", `files = ["scripts/x.bash"]`},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(c.decls)).Undeclared
			if !slices.ContainsFunc(rules(got), func(id string) bool { return id == builtin.TestReadsUndeclared }) {
				t.Fatalf("got %v", got)
			}
			if !strings.Contains(got[len(got)-1].Message, c.want) {
				t.Errorf("got %v, want %q", got, c.want)
			}
		})
	}
}

func TestAWorkingDirectoryThatIsNotThePackagesIsNotReported(t *testing.T) {
	for name, decls := range map[string]string{
		"after a change to a temporary directory": "func TestX(t *testing.T) {\n\tt.Chdir(t.TempDir())\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))\n}",
		"a range over other values":               "const d = \"../..\"\n\nfunc TestX(t *testing.T) {\n\tfor _, d := range []string{\"n\"} {\n\t\tt.Log(filepath.Join(d, \"scripts\", \"x.bash\"))\n\t}\n}",
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(decls)).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// A file of the package is not called one outside it.
func TestAFileOfThePackageIsNotSaidToBeOutsideIt(t *testing.T) {
	got := checkWith(t, source("const here = \".\"\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(here, \"x.json\")) }"), map[string]string{"tests/reads/x.json": "{}\n"}).Undeclared
	if len(got) != 1 || strings.Contains(got[0].Message, "outside its package") {
		t.Fatalf("got %v", got)
	}
}
