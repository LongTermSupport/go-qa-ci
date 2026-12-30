package ci

import (
	"fmt"
	"io/fs"
	"os"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
)

const (
	goQaCIPrefix = "LongTermSupport/go-qa-ci/"
	localPrefix  = "./.github/workflows/"
	refInput     = "go-qa-ci-ref"
	commitLength = 40
)

// pinSite is one place that names the go-qa-ci commit.
type pinSite struct {
	file string
	line int
	// what is how the place names it: the reusable workflow's uses: or the go-qa-ci-ref input.
	what string
	ref  string
}

// ScanPins reads every workflow under .github/workflows of root and reports each place that names
// the go-qa-ci commit, a reusable workflow's uses:, a step's uses: or a go-qa-ci-ref input, that
// is not a full commit or does not name the same commit as the first. The second result lists
// what could not be judged, each as a line that says what was left unchecked and why.
func ScanPins(root string) (findings []finding.Finding, notChecked []string, err error) {
	repo := os.DirFS(root)
	files, err := workflowFiles(repo)
	if err != nil {
		return nil, nil, err
	}
	var sites []pinSite
	for _, file := range files {
		data, readErr := fs.ReadFile(repo, file)
		if readErr != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", file, readErr)
		}
		var doc yaml.Node
		if err = yaml.Unmarshal(data, &doc); err != nil {
			return nil, nil, fmt.Errorf("parsing %s: %w", file, err)
		}
		if len(doc.Content) == 0 {
			continue
		}
		fileSites, unchecked := workflowSites(file, mapValue(doc.Content[0], "jobs"))
		sites = append(sites, fileSites...)
		notChecked = append(notChecked, unchecked...)
	}
	findings = judgeSites(sites)
	// The first full commit is the one every other place and every release is compared with.
	for _, site := range sites {
		if !isCommit(site.ref) {
			continue
		}
		released, unchecked, releaseErr := judgeReleases(root, site)
		if releaseErr != nil {
			return nil, nil, releaseErr
		}
		return append(findings, released...), append(notChecked, unchecked...), nil
	}
	return findings, notChecked, nil
}

// workflowSites is the places of one workflow's jobs that name the go-qa-ci commit, and the lines
// for those it cannot judge.
func workflowSites(file string, jobs *yaml.Node) (sites []pinSite, notChecked []string) {
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 1; i < len(jobs.Content); i += 2 {
		job := jobs.Content[i]
		uses := mapValue(job, "uses")
		if uses != nil && strings.HasPrefix(uses.Value, localPrefix) {
			notChecked = append(notChecked, fmt.Sprintf("not checked: %s:%d: %s is a workflow of this repository, "+
				"which has no commit to compare", file, uses.Line, uses.Value))
		}
		candidates := []*yaml.Node{uses}
		if steps := mapValue(job, "steps"); steps != nil {
			for _, step := range steps.Content {
				candidates = append(candidates, mapValue(step, "uses"))
			}
		}
		for _, candidate := range candidates {
			if candidate == nil || !strings.HasPrefix(candidate.Value, goQaCIPrefix) {
				continue
			}
			_, ref, _ := strings.Cut(candidate.Value, "@")
			if strings.Contains(ref, "${{") {
				notChecked = append(notChecked, expressionLine(file, candidate.Line, "uses"))
				continue
			}
			sites = append(sites, pinSite{file: file, line: candidate.Line, what: "uses", ref: ref})
		}
		if input := mapValue(mapValue(job, "with"), refInput); input != nil {
			if strings.Contains(input.Value, "${{") {
				notChecked = append(notChecked, expressionLine(file, input.Line, refInput))
				continue
			}
			sites = append(sites, pinSite{file: file, line: input.Line, what: refInput, ref: input.Value})
		}
	}
	return sites, notChecked
}

// expressionLine names a place whose commit is an expression, which names no commit until the
// workflow runs.
func expressionLine(file string, line int, what string) string {
	return fmt.Sprintf("not checked: %s:%d: %s is an expression, which names no commit until "+
		"the workflow runs", file, line, what)
}

// judgeSites refuses each site whose reference is not a full commit and each commit that differs
// from the first commit named.
func judgeSites(sites []pinSite) []finding.Finding {
	var findings []finding.Finding
	var first *pinSite
	for i, s := range sites {
		if !isCommit(s.ref) {
			findings = append(findings, finding.Finding{
				Rule: builtin.CIPinSites, Path: s.file, Line: s.line,
				Message: fmt.Sprintf("%s names %q, which is not a commit; "+
					"name the full %d-character commit", s.what, s.ref, commitLength),
			})
			continue
		}
		if first == nil {
			first = &sites[i]
			continue
		}
		if s.ref != first.ref {
			findings = append(findings, finding.Finding{
				Rule: builtin.CIPinSites, Path: s.file, Line: s.line,
				Message: fmt.Sprintf("%s names %s, but %s:%d names %s; "+
					"move every place that names the go-qa-ci commit to one commit",
					s.what, s.ref, first.file, first.line, first.ref),
			})
		}
	}
	return findings
}

// isCommit reports a full lowercase hexadecimal commit hash.
func isCommit(ref string) bool {
	if len(ref) != commitLength {
		return false
	}
	return !strings.ContainsFunc(ref, func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'f')
	})
}

// mapValue is the value under key of a mapping node, or nil when the node is no mapping or has no
// such key.
func mapValue(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}
