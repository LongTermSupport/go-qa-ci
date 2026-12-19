package bashlimitscore

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const allowlistRel = "qa/bash-limits.allowlist"

// script is a bash file of n code lines.
func script(n int) string {
	return "#!/usr/bin/bash\n# comment\n" + strings.Repeat("echo x\n", n)
}

// gitIn runs git in dir and fails the test on any error.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)
	if _, err := (OSGit{}).Run(context.Background(), dir, full...); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

func inRoot(t *testing.T, root string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

func put(t *testing.T, root, rel, content string) {
	t.Helper()
	r := inRoot(t, root)
	if err := r.MkdirAll(filepath.Dir(rel), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteFile(rel, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readAllowlist(t *testing.T, root string) string {
	t.Helper()
	b, err := inRoot(t, root).ReadFile(allowlistRel)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// repo is a committed git repository: one small script, one long allowlisted script, an exempt
// bootstrap and test suite, and the allowlist.
func repo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "scripts/small.bash", script(5))
	put(t, root, "files/bin/long", script(80))
	put(t, root, "run.bash", script(500))
	put(t, root, "scripts/test-x.bash", script(500))
	put(t, root, "README.md", "# docs\n")
	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}, "run.bash": {Code: 500, Stmts: 500}}.Format())
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "seed")
	return root
}

// result is one run: its error, and its findings and verdict flattened for needles.
type result struct {
	res     Result
	failure error
	// code, out and err are the run as a command would have reported it.
	code     int
	out, err string
}

// text is everything the run said, for needles.
func (r result) text() string {
	var b strings.Builder
	for _, f := range r.res.Findings {
		b.WriteString(f.Msg + "\n")
	}
	b.WriteString(strings.Join(r.res.Notes, "\n") + "\n" + r.res.Verdict)
	if r.failure != nil {
		b.WriteString("\n" + r.failure.Error())
	}
	return b.String()
}

// run checks root against HEAD, as no test repository has an origin.
func run(t *testing.T, root string, args ...string) result {
	t.Helper()
	return runArgs(t, root, true, args...)
}

// Exit codes the tests speak in.
const (
	ExitOK        = 0
	ExitFailure   = 1
	ExitCannotRun = 2
)

func legacy(res Result, err error) result {
	r := result{res: res, failure: err}
	r.err = r.text()
	r.out = res.Verdict
	switch {
	case err != nil:
		r.code = ExitCannotRun
	case len(res.Findings) > 0:
		r.code = ExitFailure
	}
	return r
}

// runArgs runs the legacy flag spelling: --base REF, --update, --remeasure, --seed.
func runArgs(t *testing.T, root string, defaultBase bool, args ...string) result {
	t.Helper()
	mode, base := ModeCheck, ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--base":
			i++
			base = args[i]
		case "--update":
			mode = ModeUpdate
		case "--remeasure":
			mode = ModeRemeasure
		case "--seed":
			mode = ModeSeed
		}
	}
	if base == "" && defaultBase && mode != ModeSeed {
		base = "HEAD"
	}
	return runMode(t, root, mode, func(o *Options) { o.Base = base })
}

func runRaw(t *testing.T, root string, args ...string) result {
	t.Helper()
	return runArgs(t, root, false, args...)
}

func runMode(t *testing.T, root string, mode Mode, edit func(*Options)) result {
	t.Helper()
	opts := Options{Dir: root, Allowlist: allowlistRel, Policy: testPolicy}
	if mode != ModeSeed {
		opts.Base = "HEAD"
	}
	if edit != nil {
		edit(&opts)
	}
	res, err := Run(context.Background(), OSGit{}, opts, mode)
	return legacy(res, err)
}

func wantFail(t *testing.T, name string, r result, needles ...string) {
	t.Helper()
	if r.failure != nil || len(r.res.Findings) == 0 {
		t.Errorf("%s: want findings, got err %v and %d finding(s)", name, r.failure, len(r.res.Findings))
	}
	for _, n := range needles {
		if !strings.Contains(r.text(), n) {
			t.Errorf("%s: output lacks %q:\n%s", name, n, r.text())
		}
	}
}

func wantPass(t *testing.T, name string, r result) {
	t.Helper()
	if r.failure != nil || len(r.res.Findings) > 0 {
		t.Fatalf("%s: err %v, findings %v", name, r.failure, r.res.Findings)
	}
}

func wantError(t *testing.T, name string, r result, needle string) {
	t.Helper()
	if r.failure == nil || !strings.Contains(r.failure.Error(), needle) {
		t.Fatalf("%s: err %v, want one naming %q", name, r.failure, needle)
	}
}

func TestCleanTreePasses(t *testing.T) {
	root := repo(t)
	r := run(t, root)
	wantPass(t, "clean", r)
	// 3 checked (small, long, run.bash), 1 exempt (the test suite), 2 allowlisted.
	for _, want := range []string{"4 bash files", "1 exempt", "3 checked", "2 allowlisted"} {
		if !strings.Contains(r.res.Verdict, want) {
			t.Errorf("verdict lacks %q: %s", want, r.res.Verdict)
		}
	}
}

func TestPlantedViolationsFail(t *testing.T) {
	cases := []struct {
		name, rel, content, needle string
	}{
		{"61 code lines", "scripts/new.bash", script(61), "61 code lines"},
		{"five functions", "scripts/new.bash", "a() { :; }\nb() { :; }\nc() { :; }\nd() { :; }\ne() { :; }\n", "5 functions"},
		{"associative array", "scripts/new.bash", "declare -A m\nm[a]=1\n", "associative array"},
		{"fzf", "scripts/new.bash", "x=$(ls | fzf)\n", "interactive UI"},
		{"extensionless", "files/bin/newtool", "#!/usr/bin/env bash\n" + strings.Repeat("echo x\n", 61), "61 code lines"},
	}
	for _, c := range cases {
		root := repo(t)
		put(t, root, c.rel, c.content)
		// Untracked: the gate holds a script to the limits before it is added.
		wantFail(t, c.name+" (untracked)", run(t, root), c.rel, c.needle)
		gitIn(t, root, "add", "-A")
		wantFail(t, c.name+" (staged)", run(t, root), c.rel, c.needle)
	}
}

func TestExactlyAtTheLimitsPasses(t *testing.T) {
	root := repo(t)
	put(t, root, "scripts/edge.bash", strings.Repeat("e() { :; }\n", 4)+strings.Repeat("echo x\n", 56))
	wantPass(t, "60 code lines and 4 functions", run(t, root))
}

func TestListedFileCannotGrow(t *testing.T) {
	root := repo(t)
	put(t, root, "files/bin/long", script(81))
	wantFail(t, "grown", run(t, root), "files/bin/long", "grew past", "code lines 81 > 80")
}

func TestListedFileThatShrankMustBeTightened(t *testing.T) {
	root := repo(t)
	put(t, root, "files/bin/long", script(70))
	wantFail(t, "shrunk", run(t, root), "files/bin/long", "tighten the record")

	wantPass(t, "update", runMode(t, root, ModeUpdate, nil))
	if got := readAllowlist(t, root); !strings.Contains(got, "files/bin/long\t70\t0\t70\t-") {
		t.Fatalf("record not lowered:\n%s", got)
	}
	wantPass(t, "after update", run(t, root))
}

func TestUpdateRemovesEntriesWithinLimitsAndGone(t *testing.T) {
	root := repo(t)
	put(t, root, "files/bin/long", script(10))
	put(t, root, allowlistRel, Allowlist{"run.bash": {Code: 500, Stmts: 500}, "files/bin/long": {Code: 80, Stmts: 80}, "files/bin/deleted": {Code: 99, Stmts: 99}}.Format())
	wantFail(t, "before", run(t, root), "now within every limit", "files/bin/deleted", "allowlisted")
	wantPass(t, "update", runMode(t, root, ModeUpdate, nil))
	got := readAllowlist(t, root)
	if strings.Contains(got, "files/bin/long\t") || strings.Contains(got, "deleted") {
		t.Fatalf("entries not removed:\n%s", got)
	}
}

func TestUpdateNeverRaisesOrAdds(t *testing.T) {
	root := repo(t)
	put(t, root, "files/bin/long", script(95))
	put(t, root, "scripts/new.bash", script(70))
	wantFail(t, "update with growth and a new offender", runMode(t, root, ModeUpdate, nil), "files/bin/long", "scripts/new.bash")
	got := readAllowlist(t, root)
	if !strings.Contains(got, "files/bin/long\t80\t0\t80\t-") || strings.Contains(got, "scripts/new.bash") {
		t.Fatalf("update raised or added a record:\n%s", got)
	}
}

func TestStaleEntryFails(t *testing.T) {
	root := repo(t)
	put(t, root, allowlistRel, Allowlist{"run.bash": {Code: 500, Stmts: 500}, "files/bin/long": {Code: 80, Stmts: 80}, "files/bin/missing": {Code: 99, Stmts: 99}}.Format())
	wantFail(t, "stale", run(t, root), "files/bin/missing", "file is gone")
}

func TestExemptedFileOnTheListIsStale(t *testing.T) {
	root := repo(t)
	put(t, root, "plans/001-x/a.bash", script(500))
	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}, "run.bash": {Code: 500, Stmts: 500}, "plans/001-x/a.bash": {Code: 500, Stmts: 500}}.Format())
	wantFail(t, "exempt entry", run(t, root), "plans/001-x/a.bash", "exempt")
}

func TestBaseRejectsAddedAndRaisedEntries(t *testing.T) {
	root := repo(t)
	put(t, root, "scripts/new.bash", script(70))
	put(t, root, allowlistRel, Allowlist{"run.bash": {Code: 500, Stmts: 500}, "files/bin/long": {Code: 80, Stmts: 80}, "scripts/new.bash": {Code: 70, Stmts: 70}}.Format())
	wantFail(t, "added entry", run(t, root), "scripts/new.bash", "new allowlist entry")

	put(t, root, "scripts/new.bash", "")
	put(t, root, "files/bin/long", script(90))
	put(t, root, allowlistRel, Allowlist{"run.bash": {Code: 500, Stmts: 500}, "files/bin/long": {Code: 90, Stmts: 90}}.Format())
	wantFail(t, "raised record", run(t, root), "files/bin/long", "raised")
}

func TestBaseThatDoesNotResolveFails(t *testing.T) {
	root := repo(t)
	r := runMode(t, root, ModeCheck, func(o *Options) { o.Base = "no-such-ref" })
	wantError(t, "unresolved base", r, "no-such-ref")
}

// A base with no allowlist is the commit that introduces it. An empty list, or the list --seed
// writes for the tree (so a repository with over-limit bash adopts the gate in one commit), is the
// baseline; anything else is an entry the base could not have, a record raised, or one that does not
// belong, and fails as the ratchet does.
func TestBaseWithoutAnAllowlistAcceptsTheSeedAndNothingElse(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "scripts/small.bash", script(5))
	put(t, root, "files/bin/long", script(80))
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "no allowlist yet")

	seeded := func(t *testing.T) result {
		t.Helper()
		return runMode(t, root, ModeCheck, func(o *Options) { o.SeedBaseline = true })
	}

	put(t, root, allowlistRel, Allowlist{}.Format())
	wantFail(t, "an empty list leaves the over-limit file a breach", seeded(t), "files/bin/long")

	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}}.Format())
	wantPass(t, "the seeded list against a base without an allowlist", seeded(t))

	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}, "scripts/small.bash": {Code: 5, Stmts: 5}}.Format())
	wantFail(t, "an entry for a file within the limits", seeded(t), "scripts/small.bash")

	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 500, Stmts: 500}}.Format())
	wantFail(t, "a record above the measured size", seeded(t), "files/bin/long")
}

// Without SeedBaseline a base with no allowlist is strict: a list holding any entry cannot be told
// from one a commit raised, so the run cannot judge it (an error, not a pass), and only an empty
// list is accepted. A QA gate fails closed.
func TestBaseWithoutAnAllowlistIsStrictByDefault(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "files/bin/long", script(80))
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "no allowlist yet")
	put(t, root, allowlistRel, Allowlist{"files/bin/long": {Code: 80, Stmts: 80}}.Format())
	wantError(t, "the seeded list against a base without an allowlist", run(t, root), "has no allowlist")
}

func TestSeed(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "scripts/small.bash", script(5))
	put(t, root, "files/bin/long", script(80))
	put(t, root, "scripts/ui.bash", "fzf\n")
	put(t, root, "qa/README", "the allowlist's directory\n")
	r := runMode(t, root, ModeSeed, nil)
	wantPass(t, "seed", r)
	got := readAllowlist(t, root)
	if !strings.Contains(got, "files/bin/long\t80\t0\t80\t-") || !strings.Contains(got, "scripts/ui.bash\t1\t0\t1\tui") || strings.Contains(got, "small.bash") {
		t.Fatalf("seed content:\n%s", got)
	}
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "seeded")
	wantPass(t, "seeded tree", run(t, root))
	before := readAllowlist(t, root)
	wantError(t, "second seed", runMode(t, root, ModeSeed, nil), "refusing")
	if readAllowlist(t, root) != before {
		t.Fatal("a refused seed changed the file")
	}
}

func TestMissingAllowlistCannotRun(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	wantError(t, "no allowlist", run(t, root), "--seed")
}

func TestMalformedAllowlistCannotRun(t *testing.T) {
	root := repo(t)
	put(t, root, allowlistRel, "garbage\n")
	if r := run(t, root); r.failure == nil {
		t.Fatal("a malformed allowlist gave a verdict")
	}
}

func TestDeletedTrackedFileIsSkipped(t *testing.T) {
	root := repo(t)
	if err := os.Remove(filepath.Join(root, "scripts/small.bash")); err != nil {
		t.Fatal(err)
	}
	wantPass(t, "deleted file", run(t, root))
}

func TestRootDefaultsToTheGitTopLevel(t *testing.T) {
	root := repo(t)
	put(t, root, "files/bin/long", script(81))
	sub := filepath.Join(root, "files", "bin")
	r := runMode(t, sub, ModeCheck, func(o *Options) { o.Base = "HEAD" })
	wantFail(t, "from a subdirectory", r, "grew past")
}

func TestExplicitRootAndAllowlist(t *testing.T) {
	root := repo(t)
	put(t, root, "other.allowlist", Allowlist{"run.bash": {Code: 500, Stmts: 500}, "files/bin/long": {Code: 80, Stmts: 80}}.Format())
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "second allowlist")
	r := runMode(t, t.TempDir(), ModeCheck, func(o *Options) { o.Root = root; o.Allowlist = "other.allowlist"; o.Base = "HEAD" })
	wantPass(t, "explicit root", r)
}

func TestNotAGitRepositoryCannotRun(t *testing.T) {
	if r := run(t, t.TempDir()); r.failure == nil {
		t.Fatal("a directory with no repository gave a verdict")
	}
}

func TestAnAllowlistOutsideTheRepositoryIsRefused(t *testing.T) {
	root := repo(t)
	for _, rel := range []string{"/abs/path", "../up"} {
		r := runMode(t, root, ModeCheck, func(o *Options) { o.Allowlist = rel })
		wantError(t, rel, r, "inside the repository")
	}
}

func TestAnInvalidPolicyIsRefused(t *testing.T) {
	root := repo(t)
	for name, pol := range map[string]Policy{
		"no reason":          {Exemptions: []Exemption{{Pattern: "x/"}}},
		"bad pattern":        {Exemptions: []Exemption{{Pattern: "[", Reason: "r"}}},
		"daemon-owned glob":  {DaemonOwned: []Exemption{{Pattern: "a/*.bash", Reason: "r"}}},
		"daemon-owned dir":   {DaemonOwned: []Exemption{{Pattern: "a/", Reason: "r"}}},
		"daemon-owned blank": {DaemonOwned: []Exemption{{Pattern: "a.bash"}}},
	} {
		r := runMode(t, root, ModeCheck, func(o *Options) { o.Policy = pol })
		if r.failure == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestARootBelowTheGitTopLevelIsRefused(t *testing.T) {
	root := repo(t)
	put(t, root, "sub/keep", "x\n")
	r := runMode(t, root, ModeCheck, func(o *Options) { o.Root = filepath.Join(root, "sub") })
	wantError(t, "root below the top level", r, "git top level")
}

func TestSeedCreatesTheAllowlistsDirectory(t *testing.T) {
	root := t.TempDir()
	gitIn(t, root, "init", "-q")
	put(t, root, "scripts/small.bash", script(5))
	r := runMode(t, root, ModeSeed, func(o *Options) { o.Allowlist = "deep/er/bash-limits.allowlist" })
	wantPass(t, "seed into a new directory", r)
}

func TestAPolicyEntryThatCouldNeverMatchIsRefused(t *testing.T) {
	root := repo(t)
	for name, pol := range map[string]Policy{
		"daemon-owned not in normal form": {DaemonOwned: []Exemption{{Pattern: "./a.bash", Reason: "r"}}},
		"daemon-owned absolute":           {DaemonOwned: []Exemption{{Pattern: "/a.bash", Reason: "r"}}},
		"directory pattern that is bad":   {Exemptions: []Exemption{{Pattern: "[/", Reason: "r"}}},
	} {
		r := runMode(t, root, ModeCheck, func(o *Options) { o.Policy = pol })
		if r.failure == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
