package cli

import (
	"context"
	"fmt"
	"strings"
)

// scanManyParentMerges scans the merges of more than two parents among commits. git has no
// automatic merge to compare one with, so the log of the range shows nothing of it. Each is
// compared with each parent in turn, and a finding is the merge's own where one of its lines is in
// no parent.
func scanManyParentMerges(ctx context.Context, top, commits string, all bool) ([]scanFinding, error) {
	args := []string{"rev-list", "--min-parents=3"}
	if !all {
		args = append(args, "--end-of-options")
	}
	merges, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return nil, err
	}
	var findings []scanFinding
	for _, merge := range strings.Fields(merges) {
		// The later of two --diff-merges is the one git takes.
		perParent, scanErr := runGitleaks(ctx, top, "--no-walk --diff-merges=separate "+merge)
		if scanErr != nil {
			return findings, scanErr
		}
		// One finding is reported against several parents, and not always at one column.
		seen := map[scanFinding]bool{}
		for _, f := range perParent {
			// gitleaks' name for the commit of such a diff is not relied on.
			f.File, f.Commit, f.StartColumn = strings.TrimPrefix(f.File, scanDstPrefix), merge, 0
			if seen[f] {
				continue
			}
			seen[f] = true
			if addedByMerge(ctx, top, f) {
				findings = append(findings, f)
			}
		}
	}
	return findings, nil
}

// addedByMerge is whether git blame gives any line of the finding to the merge itself, which it
// does for a line no parent holds. Where git cannot say, the finding is kept.
func addedByMerge(ctx context.Context, top string, f scanFinding) bool {
	lines := fmt.Sprintf("%d,%d", f.StartLine, max(f.EndLine, f.StartLine))
	// The empty file name clears the revisions the user has blame look past, which would give the
	// merge's line to a parent with one like it.
	blame, err := gitOutput(ctx, top, "blame", "--porcelain", "--no-textconv", "--ignore-revs-file=",
		"-L", lines, f.Commit, "--", f.File)
	if err != nil {
		return true
	}
	// Each line's header begins with the commit it is from; the line itself follows a tab.
	for line := range strings.Lines(blame) {
		if strings.HasPrefix(line, f.Commit+" ") {
			return true
		}
	}
	return false
}
