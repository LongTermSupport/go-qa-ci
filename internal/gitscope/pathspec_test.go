package gitscope_test

import (
	"context"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
)

// The environment can change how git reads a pathspec; go-qa's "*.go" must still mean every Go
// file, however deep.
func TestGoFilesAreEveryDepthWhateverTheEnvironmentSaysOfPathspecs(t *testing.T) {
	for _, variable := range []string{"GIT_GLOB_PATHSPECS", "GIT_LITERAL_PATHSPECS", "GIT_NOGLOB_PATHSPECS"} {
		t.Run(variable, func(t *testing.T) {
			root := tree(t, map[string]string{"x.go": "package x\n", "p/p.go": "package p\n"}, true)
			t.Setenv(variable, "1")
			got, err := gitscope.GoFiles(context.Background(), root)
			slices.Sort(got)
			if err != nil || !slices.Equal(got, []string{"p/p.go", "x.go"}) {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}
