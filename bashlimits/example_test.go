package bashlimits_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/LongTermSupport/go-qa-ci/bashlimits"
)

// A repository tests its own exemption table with the Policy methods.
func ExamplePolicy_ExemptionFor() {
	p := bashlimits.Policy{
		Exemptions:  []bashlimits.Exemption{{Pattern: "tests/", Reason: "test suites", Tests: true}},
		DaemonOwned: []bashlimits.Exemption{{Pattern: "bin/owned", Reason: "the daemon writes it"}},
	}
	fmt.Println(p.Validate())
	fmt.Println(p.ExemptionFor("tests/a/b.bash"))
	fmt.Println(p.ExemptionFor("bin/owned"))
	fmt.Println(p.ExemptionFor("bin/other"))
	fmt.Println(p.IsDaemonOwned("bin/owned"), p.IsTestCode("tests/x.bash"))
	// Output:
	// <nil>
	// test suites true <nil>
	// the daemon writes it true <nil>
	//  false <nil>
	// true true
}

// Run checks the repository at the root against the limits: here a repository holding one small
// script, with an empty allowlist, against its own HEAD as the base.
func ExampleRun() {
	root, err := os.MkdirTemp("", "bashlimits-example")
	if err != nil {
		fmt.Println(err)
		return
	}
	defer func() {
		if err := os.RemoveAll(root); err != nil {
			fmt.Println(err)
		}
	}()
	if err := os.WriteFile(filepath.Join(root, "hello.bash"), []byte("#!/usr/bin/env bash\nset -euo pipefail\necho hi\n"), 0o600); err != nil {
		fmt.Println(err)
		return
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=x", "-c", "user.email=x@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			fmt.Println(err, string(out))
			return
		}
	}
	res, err := bashlimits.Run(context.Background(), bashlimits.OSGit{}, bashlimits.Options{
		Root: root, Dir: root, Allowlist: "scripts/bash-limits.allowlist", Program: "qa-bash-limits",
	}, bashlimits.ModeSeed)
	fmt.Println(res.Seeded, res.SeedCount, err)
	// Output: true 0 <nil>
}
