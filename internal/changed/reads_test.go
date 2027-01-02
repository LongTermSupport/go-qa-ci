package changed_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/changed"
)

// scripted is a project whose package reads has a test that reads a script outside it.
func scripted(t *testing.T) string {
	t.Helper()
	dir := project(t)
	write(t, dir, "scripts/x.bash", "exit 0\n")
	write(t, dir, "reads/reads_test.go", "package reads\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"+
		"func TestScript(t *testing.T) {\n\tif _, err := os.ReadFile(\"../scripts/x.bash\"); err != nil {\n\t\tt.Fatal(err)\n\t}\n}\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-m", "script")
	write(t, dir, "scripts/x.bash", "exit 1\n")
	return dir
}

func TestADeclaredReadRunsThePackageThatReads(t *testing.T) {
	plan := computeWith(t, scripted(t), changed.Options{
		Reads: []changed.Read{{Files: []string{"scripts/*.bash"}, Packages: []string{"reads"}}},
	})
	if got := plan.Packages[""]; !slices.Equal(got, []string{"./reads"}) {
		t.Fatalf("packages %v, want ./reads", got)
	}
	if len(plan.Changed) != 0 || len(plan.Unread) != 0 {
		t.Fatalf("changed %v, unread %v, want neither", plan.Changed, plan.Unread)
	}
	if got := plan.Describe(); !strings.Contains(got, "1 declared package") {
		t.Errorf("description %q", got)
	}
}

func TestADeclaredReadOfAnUnchangedFileRunsNothing(t *testing.T) {
	plan := computeWith(t, scripted(t), changed.Options{
		Reads: []changed.Read{{Files: []string{"data/**"}, Packages: []string{"reads"}}},
	})
	if len(plan.Packages) != 0 {
		t.Fatalf("packages %v", plan.Packages)
	}
}

func TestADeclarationNamingNoPackageIsAnError(t *testing.T) {
	_, err := changed.Compute(t.Context(), changed.Options{
		Root: scripted(t), Modules: []string{""},
		Reads: []changed.Read{{Files: []string{"scripts/*.bash"}, Packages: []string{"nosuch"}}},
	})
	if err == nil || !strings.Contains(err.Error(), `"nosuch" names no package`) {
		t.Fatalf("err %v, want one saying the entry names no package", err)
	}
}

// A package that reads the whole module is declared with "**", which any changed file matches.
func TestAMatchAllDeclarationNamesEveryFileAndTheRootPackage(t *testing.T) {
	read := changed.Read{Files: []string{"**"}, Packages: []string{"."}}
	if !read.Matches("top") || !read.Matches("a/b/c") || !read.Names(".") {
		t.Fatalf("%v", read)
	}
}

// With no declaration nothing says who reads the script, and the summary names it.
func TestAChangedFileNoPackageIsKnownToReadIsNamed(t *testing.T) {
	plan := computeWith(t, scripted(t), changed.Options{})
	if !slices.Equal(plan.Unread, []string{"scripts/x.bash"}) {
		t.Fatalf("unread %v", plan.Unread)
	}
	if got := plan.Describe(); !strings.Contains(got, "no package is known to read") || !strings.Contains(got, "scripts/x.bash") {
		t.Errorf("description %q", got)
	}
}
