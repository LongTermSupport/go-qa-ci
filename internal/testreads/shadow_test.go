package testreads_test

import (
	"testing"
)

const finder = "func root() string {\n\tdir, _ := os.Getwd()\n\treturn dir\n}\n\n"

// A name of a function's own that equals a finder's is not a use of the finder.
func TestANameThatEqualsAFindersDoesNotMakeAFunctionOne(t *testing.T) {
	const use = "\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(other(t.TempDir()), \"a\")) }"
	for name, decls := range map[string]string{
		"a parameter":      "func other(root string) string { return root }",
		"a local variable": "func other(dir string) string {\n\troot := dir\n\treturn root\n}",
		"a range variable": "func other(dir string) string {\n\tfor _, root := range []string{dir} {\n\t\treturn root\n\t}\n\treturn dir\n}",
		"a field":          "type cfg struct{ root string }\n\nfunc other(dir string) string { return cfg{root: dir}.root }",
		"a method":         "type cfg struct{}\n\nfunc (cfg) root(dir string) string { return dir }\n\nfunc other(dir string) string { return cfg{}.root(dir) }",
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(finder+decls+use)).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// The finder is still seen where its name means the finder.
func TestAFinderIsStillSeenBesideALocalOfItsName(t *testing.T) {
	for name, decls := range map[string]string{
		"defining the local": "func other() string {\n\troot := root()\n\treturn root\n}",
		"after the block":    "func other() string {\n\tif true {\n\t\troot := \"x\"\n\t\t_ = root\n\t}\n\treturn root()\n}",
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source(finder+decls+"\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(other(), \"a\")) }")).Undeclared
			if len(got) != 1 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestAChangeToATemporaryDirectoryMadeInAHelper(t *testing.T) {
	decls := "func inTemp(t *testing.T) { t.Chdir(t.TempDir()) }\n\nfunc TestX(t *testing.T) {\n\tinTemp(t)\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))\n}"
	if got := check(t, source(decls)).Undeclared; len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestAClosuresParameterLeavesTheNameOutsideIt(t *testing.T) {
	decls := "func TestX(t *testing.T) {\n\tbase := filepath.Join(\"..\", \"..\")\n\t_ = func(base string) {}\n\tt.Log(filepath.Join(base, \"scripts\", \"x.bash\"))\n}"
	if got := check(t, source(decls)).Undeclared; len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}

// go/parser accepts a bare return of a function with an empty result list.
func TestABareReturnWithNoResultIsRead(t *testing.T) {
	decls := "func nothing() () { return }\n\nfunc TestX(t *testing.T) { t.Log(filepath.Join(nothing(), \"a\")) }"
	if got := check(t, source(decls)).Undeclared; len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
