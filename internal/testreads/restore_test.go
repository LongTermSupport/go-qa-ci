package testreads_test

import (
	"testing"
)

const getwdAfterHelper = "\n\nfunc TestX(t *testing.T) {\n\tinTemp(t)\n\tdir, _ := os.Getwd()\n\tt.Log(filepath.Join(dir, \"a\"))\n}"

// A helper that does not surely leave the working directory in a temporary one leaves the
// caller's os.Getwd a place of the project.
func TestAHelperThatDoesNotLeaveTheTestInATemporaryDirectory(t *testing.T) {
	for name, helper := range map[string]string{
		"changing back when it returns": "func inTemp(t *testing.T) {\n\told, _ := os.Getwd()\n\t_ = os.Chdir(t.TempDir())\n\tdefer os.Chdir(old)\n}",
		"changing inside a subtest":     "func inTemp(t *testing.T) { t.Run(\"x\", func(t *testing.T) { t.Chdir(t.TempDir()) }) }",
		"changing in one branch":        "func inTemp(t *testing.T) {\n\tif testing.Short() {\n\t\tt.Chdir(t.TempDir())\n\t}\n}",
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(helper+getwdAfterHelper)).Undeclared; len(got) != 1 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

func TestAHelperThatLeavesTheTestInATemporaryDirectory(t *testing.T) {
	for name, helper := range map[string]string{
		"checking the error":     "func inTemp(t *testing.T) {\n\tdir := t.TempDir()\n\tif err := os.Chdir(dir); err != nil {\n\t\tt.Fatal(err)\n\t}\n}",
		"through another helper": "func move(t *testing.T) { t.Chdir(t.TempDir()) }\n\nfunc inTemp(t *testing.T) { move(t) }",
	} {
		t.Run(name, func(t *testing.T) {
			if got := check(t, source(helper+getwdAfterHelper)).Undeclared; len(got) != 0 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// A closure's parameter hides the name outside it only inside the closure, wherever it stands.
func TestAClosuresParameterIsItsOwn(t *testing.T) {
	const base = "base := filepath.Join(\"..\", \"..\")"
	for name, row := range map[string]struct {
		body string
		want int
	}{
		"inside the closure":    {base + "\n\t_ = func(base string) { t.Log(filepath.Join(base, \"scripts\", \"x.bash\")) }\n\t_ = base", 0},
		"assigned inside it":    {base + "\n\t_ = func(base string) { base = t.TempDir() }\n\tt.Log(filepath.Join(base, \"scripts\", \"x.bash\"))", 1},
		"before the name it is": {"_ = func(base string) {}\n\t" + base + "\n\tt.Log(filepath.Join(base, \"scripts\", \"x.bash\"))", 1},
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source("func TestX(t *testing.T) {\n\t"+row.body+"\n}")).Undeclared
			if len(got) != row.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}
