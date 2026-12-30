package runners

import "testing"

// go prints a load error as a chain of tab-indented lines under a "go:" head; what a failed git or
// proxy says follows the first error line, on lines that are tab-indented too.
func TestOnlyTheFirstLineOfALoadErrorNamesItsPackage(t *testing.T) {
	const head = "go: example.com/extra imports\n"
	siblings := []string{"example.com/sib"}
	for name, row := range map[string]struct {
		stderr    string
		tolerated bool
	}{
		"a sibling git cannot fetch": {
			stderr: head + "\texample.com/sib: git ls-remote -q origin: exit status 128:\n" +
				"\tfatal: could not read Username\n\tConfirm the import path was entered correctly.\n",
			tolerated: true,
		},
		"through a chain": {
			stderr:    head + "\texample.com/extra/a imports\n\texample.com/sib: cannot find module providing package\n",
			tolerated: true,
		},
		"another module": {stderr: head + "\texample.com/other: cannot find module providing package\n\texample.com/sib: x\n"},
		"a sibling, then another": {
			stderr: head + "\texample.com/sib: x\n" + head + "\texample.com/other: x\n",
		},
		"a head with no error line": {stderr: head + "\texample.com/sib: x\n" + head},
		"an error of another kind":  {stderr: head + "\texample.com/sib: x\ngo: updates to go.mod needed\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := onlySiblingsUnresolved(row.stderr, "example.com/extra", siblings); got != row.tolerated {
				t.Errorf("tolerated = %v, want %v\n%s", got, row.tolerated, row.stderr)
			}
		})
	}
}
