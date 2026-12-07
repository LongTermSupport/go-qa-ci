package godeps

import (
	"context"
	"fmt"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// Keepouts holds each keepout row to go list: the packages `go list -deps` reaches from the row's
// package, in dir (the module), must not include the row's module. A package go list cannot list
// reaches no verdict, which is an error and never a pass.
func Keepouts(ctx context.Context, dir string, rows []Row) ([]Finding, error) {
	var findings []Finding
	for _, r := range rows {
		out, err := runners.Capture(ctx, dir, "go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}{{end}}", r.Package)
		if err != nil {
			return nil, fmt.Errorf("listing the dependencies of %s: %w", r.Package, err)
		}
		if out.Code != 0 {
			return nil, fmt.Errorf("go list -deps %s failed (exit %d), so keepout %s could not be judged: %s",
				r.Package, out.Code, r.Module, strings.TrimSpace(out.Stderr))
		}
		for line := range strings.SplitSeq(out.Stdout, "\n") {
			if strings.TrimSpace(line) == r.Module {
				findings = append(findings, Finding{
					Rule:      builtin.GoDepsKeepout,
					Message:   fmt.Sprintf("%s reaches %s, which the allowlist keeps out of it: cut the dependency path, or change the boundary in the allowlist with its reason", r.Package, r.Module),
					Line:      r.Line,
					Allowlist: true,
				})
				break
			}
		}
	}
	return findings, nil
}
