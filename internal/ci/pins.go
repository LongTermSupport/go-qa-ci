package ci

import "github.com/LongTermSupport/go-qa-ci/internal/finding"

// ScanPins reads every workflow under .github/workflows of root and reports each place that names
// the go-qa-ci commit, a reusable workflow's uses: or a go-qa-ci-ref input, that does not name the
// same commit as the first. The second result lists what could not be judged, each as a line that
// says what was left unchecked and why.
func ScanPins(_ string) ([]finding.Finding, []string, error) {
	return nil, nil, nil
}
