package ci

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/finding"
	"github.com/LongTermSupport/go-qa-ci/internal/gitscope"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

const (
	goQaCIModule = "github.com/LongTermSupport/go-qa-ci"
	goQaCIRepo   = "https://" + goQaCIModule
	pseudoLength = 12

	noReleaseRequired = "not checked: no go.mod requires go-qa-ci, so no release is compared"
)

// release is one require of go-qa-ci in one go.mod of the project.
type release struct {
	file     string
	line     int
	version  string
	replaced bool
}

// uncompared is why a release's commit cannot be known without the network.
type uncompared string

// judgeReleases compares the release each go.mod of root requires with the commit that site names.
// A release whose commit cannot be known without the network is listed as not checked.
func judgeReleases(root string, site pinSite) (findings []finding.Finding, notChecked []string, err error) {
	ignored, err := gitscope.Ignored(context.Background(), root)
	if err != nil {
		return nil, nil, fmt.Errorf("finding what git ignores: %w", err)
	}
	releases, err := requiredReleases(os.DirFS(root), ignored)
	if err != nil {
		return nil, nil, err
	}
	if len(releases) == 0 {
		return nil, []string{noReleaseRequired}, nil
	}
	for _, r := range releases {
		refusal, why, judgeErr := judgeRelease(root, r, site)
		if judgeErr != nil {
			return nil, nil, judgeErr
		}
		if why != "" {
			notChecked = append(notChecked, fmt.Sprintf("not checked: %s:%d: the release named in go.mod "+
				"is not compared with the commit: %s", r.file, r.line, why))
		}
		if refusal != "" {
			findings = append(findings, finding.Finding{
				Rule: builtin.CIPinSites, Path: r.file, Line: r.line, Message: refusal,
			})
		}
	}
	return findings, notChecked, nil
}

// judgeRelease is the refusal of one release, or why it could not be compared, or neither when it
// is the release of the commit site names.
func judgeRelease(root string, r release, site pinSite) (refusal string, why uncompared, err error) {
	if r.replaced {
		return "", "a replace directive stands in for the module", nil
	}
	if module.IsPseudoVersion(r.version) {
		refusal, err = judgePseudoVersion(r, site)
		return refusal, "", err
	}
	info, why, err := cachedInfo(root, r.version)
	if err != nil || why != "" {
		return "", why, err
	}
	switch {
	case strings.TrimSuffix(info.Origin.URL, ".git") != goQaCIRepo:
		return "", "its module cache entry was fetched from another repository", nil
	// Only a tag can name another release: an entry fetched by a branch, or one that records no
	// ref, is compared by its commit.
	case strings.HasPrefix(info.Origin.Ref, "refs/tags/") && info.Origin.Ref != "refs/tags/"+r.version:
		return fmt.Sprintf("go.mod requires go-qa-ci %s, but its module cache entry was fetched from %q; "+
			"fetch the release again", r.version, info.Origin.Ref), "", nil
	case info.Origin.Hash != site.ref:
		return differs(r.version, info.Origin.Hash, site), "", nil
	}
	return "", "", nil
}

// judgePseudoVersion compares the commit a pseudo-version ends with, which starts the full commit.
func judgePseudoVersion(r release, site pinSite) (string, error) {
	rev, err := module.PseudoVersionRev(r.version)
	if err != nil {
		return "", fmt.Errorf("reading the commit of %s:%d: %w", r.file, r.line, err)
	}
	if len(rev) != pseudoLength || !strings.HasPrefix(site.ref, rev) {
		return differs(r.version, rev, site), nil
	}
	return "", nil
}

func differs(version, commit string, site pinSite) string {
	return fmt.Sprintf("go.mod requires go-qa-ci %s, which is commit %s, but %s:%d names %s; "+
		"move the release go.mod requires and every place that names the commit to one release",
		version, commit, site.file, site.line, site.ref)
}

// moduleInfo is what the module cache records about a fetched release.
type moduleInfo struct {
	Origin struct {
		URL  string
		Hash string
		Ref  string
	}
}

// cachedInfo reads the module cache's record of a release, the cache being the one the go command
// run in root uses.
func cachedInfo(root, version string) (info moduleInfo, why uncompared, err error) {
	out, err := runners.Capture(context.Background(), root, "go", "env", "GOMODCACHE")
	if err != nil {
		return info, "", fmt.Errorf("finding the module cache: %w", err)
	}
	if out.Code != 0 {
		return info, "", fmt.Errorf("finding the module cache: go env exited %d: %s", out.Code, out.Combined())
	}
	escapedPath, err := module.EscapePath(goQaCIModule)
	if err != nil {
		return info, "", fmt.Errorf("naming the module cache entry: %w", err)
	}
	escapedVersion, err := module.EscapeVersion(version)
	if err != nil {
		return info, "", fmt.Errorf("naming the module cache entry of %s: %w", version, err)
	}
	name := path.Join("cache", "download", escapedPath, "@v", escapedVersion+".info")
	data, err := fs.ReadFile(os.DirFS(strings.TrimSpace(out.Stdout)), name)
	if errors.Is(err, fs.ErrNotExist) {
		return info, uncompared(version + " has no entry in the module cache"), nil
	}
	if err != nil {
		return info, "", fmt.Errorf("reading the module cache entry of %s: %w", version, err)
	}
	if err = json.Unmarshal(data, &info); err != nil {
		return info, "", fmt.Errorf("parsing the module cache entry of %s: %w", version, err)
	}
	if !isCommit(info.Origin.Hash) {
		return info, uncompared("the module cache entry of " + version + " records no commit"), nil
	}
	return info, "", nil
}

// requiredReleases is the go-qa-ci requires of every go.mod the go command would build from:
// none under testdata, vendor, or a directory whose name starts with a dot or an underscore. Nor
// one git ignores, as no other checkout holds it.
func requiredReleases(repo fs.FS, ignored []string) ([]release, error) {
	var releases []release
	err := fs.WalkDir(repo, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if p != "." && (ignoredByGo(d.Name()) || gitscope.Under(p, ignored)) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != "go.mod" || gitscope.Under(p, ignored) {
			return nil
		}
		found, err := releasesOf(repo, p)
		releases = append(releases, found...)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading the project's go.mod files: %w", err)
	}
	return releases, nil
}

func ignoredByGo(dir string) bool {
	return dir == "testdata" || dir == "vendor" || strings.HasPrefix(dir, ".") || strings.HasPrefix(dir, "_")
}

// releasesOf is the go-qa-ci requires of one go.mod.
func releasesOf(repo fs.FS, file string) ([]release, error) {
	data, err := fs.ReadFile(repo, file)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", file, err)
	}
	parsed, err := modfile.Parse(file, data, nil)
	if err != nil {
		return nil, fmt.Errorf("parsing %s: %w", file, err)
	}
	replaced := false
	for _, r := range parsed.Replace {
		replaced = replaced || r.Old.Path == goQaCIModule
	}
	var releases []release
	for _, r := range parsed.Require {
		if r.Mod.Path == goQaCIModule {
			releases = append(releases, release{
				file: file, line: r.Syntax.Start.Line, version: r.Mod.Version, replaced: replaced,
			})
		}
	}
	return releases, nil
}
