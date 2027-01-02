package testreads_test

import "testing"

const (
	movesAway = "func(t *testing.T) { t.Chdir(t.TempDir()) }"
	readsHere = "\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))"
)

// A function run as a subtest changes its own directory only, whether it is written at the call
// or named there.
func TestANamedFunctionRunAsASubtestLeavesTheParentWhereItWas(t *testing.T) {
	for name, row := range map[string]struct {
		decls string
		want  int
	}{
		"a local name":          {"func TestX(t *testing.T) {\n\tf := " + movesAway + "\n\tt.Run(\"x\", f)" + readsHere + "\n}", 1},
		"a declared variable":   {"func TestX(t *testing.T) {\n\tvar f = " + movesAway + "\n\tt.Run(\"x\", f)" + readsHere + "\n}", 1},
		"an assigned variable":  {"func TestX(t *testing.T) {\n\tvar f func(t *testing.T)\n\tf = " + movesAway + "\n\tt.Run(\"x\", f)" + readsHere + "\n}", 1},
		"a function of its own": {"func moves(t *testing.T) { t.Chdir(t.TempDir()) }\n\nfunc TestX(t *testing.T) {\n\tt.Run(\"x\", moves)" + readsHere + "\n}", 1},
		"read inside it":        {"func TestX(t *testing.T) {\n\tf := func(t *testing.T) {\n\t\tt.Chdir(t.TempDir())" + readsHere + "\n\t}\n\tt.Run(\"x\", f)\n}", 0},
		"also called directly":  {"func TestX(t *testing.T) {\n\tf := " + movesAway + "\n\tt.Run(\"x\", f)\n\tf(t)" + readsHere + "\n}", 0},
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(row.decls)).Undeclared; len(got) != row.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}
