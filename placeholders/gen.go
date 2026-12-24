//go:build ignore

// gen writes gitleaks.toml from list.tsv. Run it with `go generate ./placeholders/`.
package main

import (
	"fmt"
	"os"

	"github.com/LongTermSupport/go-qa-ci/placeholders"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	list, err := placeholders.Load()
	if err != nil {
		return err
	}
	return os.WriteFile("gitleaks.toml", list.GitleaksConfig(), 0o644)
}
