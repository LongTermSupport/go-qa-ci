package runners

import (
	"slices"
	"testing"
)

// The parallelism keys reach go test as -p and -parallel on the command line, so they win over a
// GOFLAGS value; zero leaves go's default and adds nothing.
func TestArgsCarryTheParallelismKeys(t *testing.T) {
	plan := TestPlan{PackageParallelism: 3, TestParallelism: 5, Timeout: "1m"}
	args := plan.args(Batch{Packages: []string{"./a"}})
	for _, pair := range [][]string{{"-p", "3"}, {"-parallel", "5"}, {"-timeout", "1m"}} {
		i := slices.Index(args, pair[0])
		if i < 0 || i+1 >= len(args) || args[i+1] != pair[1] {
			t.Errorf("args %v lack %v", args, pair)
		}
	}
	if args[len(args)-1] != "./a" {
		t.Errorf("packages must come last: %v", args)
	}
}

func TestArgsLeaveGosDefaultsWhenTheKeysAreZero(t *testing.T) {
	args := TestPlan{}.args(Batch{})
	for _, flag := range []string{"-p", "-parallel"} {
		if slices.Contains(args, flag) {
			t.Errorf("zero must add no %s: %v", flag, args)
		}
	}
}
