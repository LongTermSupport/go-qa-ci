package testreads_test

import (
	"testing"
)

// What a closure assigns to its own parameter is what the parameter holds inside it.
func TestAClosureAssigningToItsParameterIsSeen(t *testing.T) {
	for name, row := range map[string]string{
		"a base found at run time": "_ = func(base string) {\n\t\tbase, _ = os.Getwd()\n\t\tt.Log(filepath.Join(base, \"a\"))\n\t}",
		"a constant base":          "_ = func(base string) {\n\t\tbase = filepath.Join(\"..\", \"..\")\n\t\tt.Log(filepath.Join(base, \"scripts\", \"x.bash\"))\n\t}",
	} {
		t.Run(name, func(t *testing.T) {
			got := check(t, source("func TestX(t *testing.T) {\n\t"+row+"\n}")).Undeclared
			if len(got) != 1 {
				t.Fatalf("got %v", got)
			}
		})
	}
}

// t.Cleanup runs when the test ends, so a restore there leaves the test where the helper put it.
func TestARestoreAtCleanupIsNotAChangeBack(t *testing.T) {
	helper := "func inTemp(t *testing.T) {\n\told, _ := os.Getwd()\n\tif err := os.Chdir(t.TempDir()); err != nil {\n\t\tt.Fatal(err)\n\t}\n\tt.Cleanup(func() { _ = os.Chdir(old) })\n}"
	if got := check(t, source(helper+getwdAfterHelper)).Undeclared; len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}
