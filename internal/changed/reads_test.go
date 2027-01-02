package changed_test

import (
	"slices"
	"testing"
)

// A test reads a script outside its package, so a change of the script alone has to run it.
func TestAChangedFileATestReadsRunsThatPackage(t *testing.T) {
	dir := project(t)
	write(t, dir, "scripts/x.bash", "exit 0\n")
	write(t, dir, "reads/reads_test.go", "package reads\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+
		"func TestScript(t *testing.T) {\n\tif _, err := os.ReadFile(\"../scripts/x.bash\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "script")
	write(t, dir, "scripts/x.bash", "exit 1\n")
	plan := compute(t, dir, "")
	if got := plan.Packages[""]; !slices.Equal(got, []string{"./reads"}) {
		t.Fatalf("packages %v, want ./reads", got)
	}
}
