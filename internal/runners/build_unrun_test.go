package runners_test

import (
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// GOFLAGS=-n has go build print its commands and compile nothing.
func TestBuildCompilesUnderGOFLAGSThatOnlyPrintCommands(t *testing.T) {
	dir := module(t, map[string]string{"lib/lib.go": libUsingHelper, "lib/lib_test.go": libTestHelper})
	t.Setenv("GOFLAGS", "-n")
	if output, ok, err := runners.Build(ctx(), dir); err == nil && ok {
		t.Errorf("a package that does not compile passed:\n%s", output)
	}
}
