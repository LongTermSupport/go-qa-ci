package vet_test

import (
	"context"
	"testing"
)

// GOFLAGS=-n has go vet print its commands and analyse nothing.
func TestVetAnalysesUnderGOFLAGSThatOnlyPrintCommands(t *testing.T) {
	dir := fixtureModule(t, map[string]string{"p.go": forbiddenSource})
	t.Setenv("GOFLAGS", "-n")
	got, err := self(t).Vet(context.Background(), dir)
	if err == nil && len(got) == 0 {
		t.Error("a module with a finding was reported clean")
	}
}
