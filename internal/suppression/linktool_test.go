package suppression_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

const ruleProject = "ruleDirs:\n  - rules\ntestConfigs:\n  - testDir: rule-tests\nutilDirs:\n  - utils\n"

// go, ast-grep and go's own module loading read files that hold no suppression, and quote what
// they cannot accept. A link among them into a file git ignores is reported and not read.
func TestScanReportsALinkAmongTheFilesToolsRead(t *testing.T) {
	for name, link := range map[string]string{
		"a C file":                     "pkg/held.c",
		"a header":                     "pkg/held.h",
		"an assembly file":             "pkg/held.s",
		"go.sum":                       "go.sum",
		"go.work.sum":                  "go.work.sum",
		"sgconfig.yml":                 "sgconfig.yml",
		"an ast-grep rule":             "rules/held.yml",
		"an ast-grep rule test":        "rule-tests/held.yaml",
		"an ast-grep utility rule":     "utils/nested/held.yml",
		"a rule under an excluded dir": "rules/excluded/held.yml",
	} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"local/held": "not for the log\n"}
			if link != "sgconfig.yml" {
				files["sgconfig.yml"] = ruleProject
			}
			dir := goProject(t, files)
			linkTo(t, dir, "local/held", link)
			opts := suppression.Options{Ignored: []string{"local/"}, Exclude: []string{"rules/excluded"}}
			if got := unread(t, dir, opts); !slices.Equal(got, []string{link}) {
				t.Errorf("got %v, want %v", got, link)
			}
		})
	}
}

// A rule directory that is itself a link into what git ignores is read by ast-grep.
func TestScanReportsALinkedRuleDirectory(t *testing.T) {
	dir := goProject(t, map[string]string{"sgconfig.yml": ruleProject, "local/rules/held.yml": "id: held\n"})
	linkTo(t, dir, "local/rules", "rules")
	opts := suppression.Options{Ignored: []string{"local/"}}
	if got := unread(t, dir, opts); !slices.Equal(got, []string{"sgconfig.yml"}) {
		t.Errorf("got %v, want sgconfig.yml", got)
	}
}

// A rule, test or utility directory that is a link to a directory of the project is read through,
// so a link among its files is judged by the name ast-grep reads it under.
func TestScanLooksIntoALinkedRuleDirectory(t *testing.T) {
	for _, named := range []string{"rules", "rule-tests", "utils"} {
		t.Run(named, func(t *testing.T) {
			dir := goProject(t, map[string]string{"sgconfig.yml": ruleProject, "local/held": "not for the log\n"})
			linkTo(t, dir, "local/held", "config/"+named+"/held.yml")
			linkTo(t, dir, "config/"+named, named)
			got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}})
			if !slices.Equal(got, []string{named + "/held.yml"}) {
				t.Errorf("got %v, want %s/held.yml", got, named)
			}
		})
	}
}

// A link git ignores is in no commit, in a rule directory as anywhere.
func TestScanPassesOverAnIgnoredLinkAmongTheRules(t *testing.T) {
	dir := goProject(t, map[string]string{"sgconfig.yml": ruleProject, "local/held": "not for the log\n"})
	linkTo(t, dir, "local/held", "rules/mine.yml")
	got := unread(t, dir, suppression.Options{Ignored: []string{"local/", "rules/mine.yml"}})
	if len(got) != 0 {
		t.Errorf("got %v, want nothing", got)
	}
}

// Under a rule directory that is itself a link, git lists what it ignores by the directory's real
// name, not by the one sgconfig.yml writes.
func TestScanPassesOverAnIgnoredLinkUnderALinkedRuleDirectory(t *testing.T) {
	dir := goProject(t, map[string]string{"sgconfig.yml": ruleProject, "local/held": "not for the log\n"})
	linkTo(t, dir, "local/held", "config/rules/mine.yml")
	linkTo(t, dir, "config/rules", "rules")
	got := unread(t, dir, suppression.Options{Ignored: []string{"local/", "config/rules/mine.yml"}})
	if len(got) != 0 {
		t.Errorf("got %v, want nothing", got)
	}
}

// A sgconfig.yml that is a link into what git ignores is not loaded: the link is the finding, and
// nothing it names is.
func TestScanDoesNotLoadALinkedProjectFile(t *testing.T) {
	dir := goProject(t, map[string]string{"local/config": ruleProject, "local/held": "not for the log\n"})
	linkTo(t, dir, "local/config", "sgconfig.yml")
	linkTo(t, dir, "local/held", "rules/held.yml")
	got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}})
	if !slices.Equal(got, []string{"sgconfig.yml"}) {
		t.Errorf("got %v, want sgconfig.yml alone", got)
	}
}

// A link to a file the project holds is read, one that go ignores by its name is passed over, and
// a file of a kind no tool reads may lead anywhere.
func TestScanPassesOverALinkNoToolReadsWithheldFilesThrough(t *testing.T) {
	dir := goProject(t, map[string]string{"local/held": "not for the log\n", "real/held.h": "\n"})
	linkTo(t, dir, "real/held.h", "pkg/held.h")
	linkTo(t, dir, "local/held", "pkg/_held.h")
	linkTo(t, dir, "local/held", "notes.txt")
	linkTo(t, dir, "local/held", "other/rule.yml")
	linkTo(t, dir, "real", "pkg/dir.s")
	if got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}}); len(got) != 0 {
		t.Errorf("got %v, want nothing", got)
	}
}

// linkTo makes name a relative symbolic link to target, both slash paths below dir.
func linkTo(t *testing.T, dir, target, name string) {
	t.Helper()
	at := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(filepath.Dir(at), filepath.Join(dir, filepath.FromSlash(target)))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(relative, at); err != nil {
		t.Fatal(err)
	}
}
