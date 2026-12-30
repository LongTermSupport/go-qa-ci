package cli

import (
	"context"
	"strings"
)

// scanManyParentMerges scans the merges of more than two parents among commits. git has no
// automatic merge to compare one with, so the log of the range shows nothing of it. Each is
// compared with each parent in turn: what is new against every one of them is what the merge
// itself adds.
func scanManyParentMerges(ctx context.Context, top, commits string, all bool) ([]scanFinding, error) {
	args := []string{"rev-list", "--min-parents=3", "--parents"}
	if !all {
		args = append(args, "--end-of-options")
	}
	merges, err := gitOutput(ctx, top, append(args, commits, "--")...)
	if err != nil {
		return nil, err
	}
	var findings []scanFinding
	for line := range strings.Lines(merges) {
		ids := strings.Fields(line)
		merge, parents := ids[0], len(ids)-1
		// The later of two --diff-merges is the one git takes.
		perParent, scanErr := runGitleaks(ctx, top, "--no-walk --diff-merges=separate "+merge)
		if scanErr != nil {
			return findings, scanErr
		}
		seen := map[scanFinding]int{}
		for _, f := range perParent {
			// gitleaks' name for the commit of such a diff is not relied on.
			f.File, f.Commit = strings.TrimPrefix(f.File, scanDstPrefix), merge
			if seen[f]++; seen[f] == parents {
				findings = append(findings, f)
			}
		}
	}
	return findings, nil
}
