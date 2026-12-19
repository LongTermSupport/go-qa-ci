package bashlimitscore

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
)

// Exemption is a kind of bash file that is exempt from the limits, and why. A Pattern ending in
// "/" covers every file below that directory; any other is matched against the whole path.
// Either way "*" and "[...]" match within one path segment only (path.Match).
//
// Tests marks an entry that names test code (suites, fixtures, testdata): the limits are for
// tooling, so an allowlist row for such a file may be dropped where the file stands.
//
// Unjudged marks bash that no rule of this gate judges: code the repository never edits
// (vendored, daemon-owned), where a finding could not be fixed here, and rule fixtures, which
// are never run and hold the patterns their rules flag on purpose.
type Exemption struct {
	Pattern  string
	Reason   string
	Tests    bool
	Unjudged bool
}

// Policy is a repository's reviewed exemptions: the kinds of file the limits do not judge, and
// the single files a hooks daemon deploys and overwrites on every upgrade. Each daemon-owned
// entry is one exact path, never a pattern; it counts only while a hooks-daemon upgrade commit
// in the history names the file in its UPGRADE_METADATA modified_files list (VerifyDaemonOwned),
// so a file only named like one is measured as any other. Keep each entry narrow, its reason
// true, and delete one that matches no file.
//
// The exemptions are from the limits only: the rule assignment-masks-substitution-failure
// (masked.go) judges every exempt file too, but an Unjudged one.
type Policy struct {
	Exemptions  []Exemption
	DaemonOwned []Exemption
}

// IsTestCode reports whether p is exempt as test code (an Exemption with Tests set).
func (pol Policy) IsTestCode(p string) bool {
	for _, e := range pol.Exemptions {
		if hit, err := matchPattern(e.Pattern, p); err == nil && hit && e.Tests {
			return true
		}
	}
	return false
}

// IsDaemonOwned reports whether p is exactly one of the daemon-owned files.
func (pol Policy) IsDaemonOwned(p string) bool {
	return pol.daemonOwnedReason(p) != ""
}

func (pol Policy) daemonOwnedReason(p string) string {
	for _, e := range pol.DaemonOwned {
		if e.Pattern == p {
			return e.Reason
		}
	}
	return ""
}

// IsUnjudged reports whether p is bash no rule of this gate judges: an Exemption with Unjudged
// set, or a daemon-owned file.
func (pol Policy) IsUnjudged(p string) (bool, error) {
	if pol.IsDaemonOwned(p) {
		return true, nil
	}
	for _, e := range pol.Exemptions {
		hit, err := matchPattern(e.Pattern, p)
		if err != nil {
			return false, err
		}
		if hit && e.Unjudged {
			return true, nil
		}
	}
	return false, nil
}

// ExemptionFor is the reason p is exempt, and whether it is.
func (pol Policy) ExemptionFor(p string) (string, bool, error) {
	if reason := pol.daemonOwnedReason(p); reason != "" {
		return reason, true, nil
	}
	for _, e := range pol.Exemptions {
		hit, err := matchPattern(e.Pattern, p)
		if err != nil {
			return "", false, err
		}
		if hit {
			return e.Reason, true, nil
		}
	}
	return "", false, nil
}

// Validate refuses an entry that cannot be told what it exempts: a pattern that does not parse,
// no reason, or a daemon-owned entry that is a pattern or a directory.
func (pol Policy) Validate() error {
	for _, e := range pol.Exemptions {
		for seg := range strings.SplitSeq(strings.TrimSuffix(e.Pattern, "/"), "/") {
			if _, err := path.Match(seg, "x"); err != nil {
				return fmt.Errorf("exemption pattern %q: %w", e.Pattern, err)
			}
		}
		if strings.TrimSpace(e.Reason) == "" {
			return fmt.Errorf("exemption %q has no reason", e.Pattern)
		}
	}
	for _, e := range pol.DaemonOwned {
		if e.Pattern == "" || strings.ContainsAny(e.Pattern, "*?[") || strings.HasSuffix(e.Pattern, "/") || !filepath.IsLocal(e.Pattern) || path.Clean(e.Pattern) != e.Pattern {
			return fmt.Errorf("daemon-owned entry %q is not one exact file path", e.Pattern)
		}
		if strings.TrimSpace(e.Reason) == "" {
			return fmt.Errorf("daemon-owned entry %q has no reason", e.Pattern)
		}
	}
	return nil
}

func matchPattern(pattern, p string) (bool, error) {
	dir, isDir := strings.CutSuffix(pattern, "/")
	if !isDir {
		hit, err := path.Match(pattern, p)
		if err != nil {
			return false, fmt.Errorf("exemption pattern %q: %w", pattern, err)
		}
		return hit, nil
	}
	want := strings.Split(dir, "/")
	got := strings.Split(p, "/")
	if len(got) <= len(want) {
		return false, nil
	}
	for i, seg := range want {
		hit, err := path.Match(seg, got[i])
		if err != nil {
			return false, fmt.Errorf("exemption pattern %q: %w", pattern, err)
		}
		if !hit {
			return false, nil
		}
	}
	return true, nil
}
