package godeps_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/godeps"
)

// keepoutModule writes a module with two commands and a replaced local dependency: ./cmd/small
// imports only the standard library, ./cmd/large imports the dependency through a shared package.
func keepoutModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, text string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("app/go.mod", "module example.com/app\n\ngo 1.26\n\nrequire example.com/heavy v0.0.0\n\nreplace example.com/heavy => ../heavy\n")
	write("heavy/go.mod", "module example.com/heavy\n\ngo 1.26\n")
	write("heavy/heavy.go", "// Package heavy is the module kept out of the small command.\npackage heavy\n\n// Weight is a value.\nconst Weight = 1\n")
	write("app/shared/shared.go", "// Package shared reaches the heavy module.\npackage shared\n\nimport \"example.com/heavy\"\n\n// Weigh is a value.\nconst Weigh = heavy.Weight\n")
	write("app/cmd/small/main.go", "// Command small does not reach the heavy module.\npackage main\n\nfunc main() {}\n")
	write("app/cmd/large/main.go", "// Command large reaches the heavy module through shared.\npackage main\n\nimport \"example.com/app/shared\"\n\nfunc main() { _ = shared.Weigh }\n")
	return filepath.Join(root, "app")
}

func TestKeepoutPassesACommandThatDoesNotReachTheModule(t *testing.T) {
	dir := keepoutModule(t)
	rows := []godeps.Row{{Kind: godeps.KindKeepout, Module: "example.com/heavy", Package: "./cmd/small", Reason: "r", Line: 9}}
	findings, err := godeps.Keepouts(context.Background(), dir, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("want none, got %v", findings)
	}
}

func TestKeepoutFindsAModuleReachedThroughASharedPackage(t *testing.T) {
	dir := keepoutModule(t)
	rows := []godeps.Row{{Kind: godeps.KindKeepout, Module: "example.com/heavy", Package: "./cmd/large", Reason: "r", Line: 9}}
	findings, err := godeps.Keepouts(context.Background(), dir, rows)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Rule != builtin.GoDepsKeepout || findings[0].Line != 9 || !findings[0].Allowlist {
		t.Fatalf("want one keepout finding at line 9, got %+v", findings)
	}
}

func TestKeepoutFailsWhenThePackageCannotBeListed(t *testing.T) {
	dir := keepoutModule(t)
	rows := []godeps.Row{{Kind: godeps.KindKeepout, Module: "example.com/heavy", Package: "./cmd/missing", Reason: "r", Line: 9}}
	if _, err := godeps.Keepouts(context.Background(), dir, rows); err == nil {
		t.Fatal("want an error: a package go list cannot list reaches no verdict")
	}
}
