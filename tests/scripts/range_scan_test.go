package scripts_test

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

// A change is judged by the commits it adds (--range). An old leak in another ref is the full
// audit's (--history) to report, so it must not block unrelated work.

// rangeFixture is a repository with an old leak on a side branch and a clean main line:
//
//	base (clean) - added (clean)       main
//	      \
//	       old (leaks the term)        side branch "old"
type rangeFixture struct {
	fixture
	base, added string
}

func newRangeFixture(t *testing.T) rangeFixture {
	t.Helper()
	f := newFixture(t)
	r := rangeFixture{fixture: f}
	r.base = commitFile(t, f.repo, "notes.txt", "first line\n", "clean base")
	git(t, f.repo, "switch", "-q", "-c", "old")
	commitFile(t, f.repo, "old.txt", "has "+plantedTerm+" here\n", "an old leak elsewhere")
	git(t, f.repo, "switch", "-q", "-")
	r.added = commitFile(t, f.repo, "more.txt", "nothing to see\n", "clean addition")
	return r
}

func TestRangeScanIgnoresAnOldLeakInAnotherRef(t *testing.T) {
	r := newRangeFixture(t)
	if out, code := scan(t, r.repo, r.denylist, "--history"); code != 1 {
		t.Fatalf("the full audit must still see the old leak: exit code = %d, want 1\n%s", code, out)
	}
	out, code := scan(t, r.repo, r.denylist, "--range", r.base+".."+r.added)
	if code != 0 {
		t.Fatalf("a clean change must pass despite the old leak elsewhere: exit code = %d, want 0\n%s", code, out)
	}
}

func TestRangeScanFailsOnALeakInANewCommit(t *testing.T) {
	r := newRangeFixture(t)
	leak := commitFile(t, r.repo, "new.txt", "has "+plantedTerm+" again\n", "a new leak")
	out, code := scan(t, r.repo, r.denylist, "--range", r.base+".."+leak)
	assertLeaksNothing(t, out, code, "range text line")
}

func TestRangeScanReadsMessagesAndIdentitiesOfNewCommits(t *testing.T) {
	cases := map[string][]string{
		"message":   {"commit", "-q", "--allow-empty", "-m", "subject names " + plantedTerm},
		"author":    {"-c", "user.name=Clean Name", "commit", "-q", "--allow-empty", "--author=" + plantedTerm + " <a@example.com>", "-m", "x"},
		"committer": {"-c", "user.name=" + plantedTerm, "commit", "-q", "--allow-empty", "--author=Clean Name <a@example.com>", "-m", "x"},
	}
	for name, commit := range cases {
		t.Run(name, func(t *testing.T) {
			r := newRangeFixture(t)
			git(t, r.repo, commit...)
			out, code := scan(t, r.repo, r.denylist, "--range", r.base+"..HEAD")
			assertLeaksNothing(t, out, code, "range text line")
		})
	}
}

func TestRangeScanOfNothingNewPasses(t *testing.T) {
	r := newRangeFixture(t)
	out, code := scan(t, r.repo, r.denylist, "--range", r.added+".."+r.added)
	if code != 0 {
		t.Fatalf("an empty range: exit code = %d, want 0\n%s", code, out)
	}
}

func TestRangeScanRefusesABadRange(t *testing.T) {
	r := newRangeFixture(t)
	for name, rng := range map[string]string{
		"unknown commit":  strings.Repeat("a", 40) + ".." + r.added,
		"an option":       "--all",
		"an option, long": "--branches=*",
		"empty":           "",
	} {
		t.Run(name, func(t *testing.T) {
			out, code := scan(t, r.repo, r.denylist, "--range", rng)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (refused)\n%s", code, out)
			}
		})
	}
}

func TestRangeScanNeedsARange(t *testing.T) {
	r := newRangeFixture(t)
	if out, code := scan(t, r.repo, r.denylist, "--range"); code == 0 {
		t.Fatalf("--range with no range passed\n%s", out)
	}
}

// A branch that carries an already-listed old commit into its range (cut before a rewrite, a sync
// merge) must pass on the list, the same list and the same rules as the full audit: only that
// commit's patch is skipped, and an unlisted commit with the same string still fails.
func TestARangeHoldingAListedCommitPassesAndAnUnlistedOneFails(t *testing.T) {
	r := newRangeFixture(t)
	listed := commitFile(t, r.repo, "carried.txt", "has "+plantedTerm+" carried\n", "an old listed commit")
	env := []string{"GQACI_DENYLIST=" + r.denylist, skipEnv + skipList(listed+" # old, listed")}

	out, code := scanWith(t, r.repo, scanOptions{env: env}, "--range", r.base+".."+listed)
	if code != 0 {
		t.Fatalf("a range holding only a listed commit: exit code = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, listed) || !strings.Contains(out, "skipped the patch of 1 listed commits") {
		t.Errorf("the skipped commit is not reported:\n%s", out)
	}

	unlisted := commitFile(t, r.repo, "again.txt", "has "+plantedTerm+" again\n", "an unlisted leak")
	out, code = scanWith(t, r.repo, scanOptions{env: env}, "--range", r.base+".."+unlisted)
	assertLeaksNothing(t, out, code, "range text line")
}

func TestARangeSkipListFollowsTheSameRules(t *testing.T) {
	r := newRangeFixture(t)
	env := []string{"GQACI_DENYLIST=" + r.denylist, skipEnv + skipList(r.base[:12]+" # short")}
	out, code := scanWith(t, r.repo, scanOptions{env: env}, "--range", r.base+".."+r.added)
	if code != 2 {
		t.Fatalf("a short sha in the list with --range: exit code = %d, want 2\n%s", code, out)
	}
}

func TestRangeHelperPushToTheDefaultBranchWhoseOldTipIsGoneIsRefused(t *testing.T) {
	r := newRangeFixture(t)
	// After the push, origin/main IS the pushed commit: the fallback range would be empty and the
	// scan would read nothing and pass. That must be refused, not passed.
	git(t, r.repo, "update-ref", "refs/remotes/origin/main", r.added)
	for name, before := range map[string]string{
		"zeros":      strings.Repeat("0", 40),
		"unknown":    strings.Repeat("b", 40),
		"no payload": "",
	} {
		t.Run(name, func(t *testing.T) {
			out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "REF_NAME=main", "BEFORE="+before, "SHA="+r.added, "DEFAULT_BRANCH=main")
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (an empty fallback range reads nothing)\n%s", code, out)
			}
		})
	}
	// Without a ref name the push cannot be told from one to the default branch: refused too.
	if out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+strings.Repeat("0", 40), "SHA="+r.added, "DEFAULT_BRANCH=main"); code != 2 {
		t.Fatalf("no ref name: exit code = %d, want 2\n%s", code, out)
	}
}

// A new branch whose tip is already on the default branch adds nothing: the range is well defined
// and empty, so it passes (otherwise every fresh branch push would go red), and says so.
func TestRangeHelperNewBranchAtTheDefaultTipPassesAndSaysSo(t *testing.T) {
	r := newRangeFixture(t)
	git(t, r.repo, "update-ref", "refs/remotes/origin/main", r.added)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "REF_NAME=ci/fresh", "BEFORE="+strings.Repeat("0", 40), "SHA="+r.added, "DEFAULT_BRANCH=main")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "mode=range\nrange=origin/main.."+r.added+"\n") || !strings.Contains(out, "0 new commits; tip already on main") {
		t.Errorf("output lacks the empty range or the note:\n%s", out)
	}
}

func TestRangeHelperRefusesAShallowCheckout(t *testing.T) {
	r := newRangeFixture(t)
	shallow := filepath.Join(t.TempDir(), "shallow")
	git(t, filepath.Dir(r.repo), "clone", "-q", "--depth", "1", "file://"+r.repo, shallow)
	head := revParse(t, shallow, "HEAD")
	zeros := strings.Repeat("0", 40)
	out, code := runRangeHelper(t, shallow, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+zeros, "SHA="+head, "DEFAULT_BRANCH=nowhere")
	if code != 2 {
		t.Fatalf("a first push in a shallow checkout would read one commit: exit code = %d, want 2\n%s", code, out)
	}
	out, code = runRangeHelper(t, shallow, "EVENT_NAME=pull_request", "PR_BASE_SHA="+head, "PR_HEAD_SHA="+head)
	if code != 2 {
		t.Fatalf("a pull request in a shallow checkout: exit code = %d, want 2\n%s", code, out)
	}
}

func TestRangeHelperMergeGroupReadsBaseToHead(t *testing.T) {
	r := newRangeFixture(t)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=merge_group", "MG_BASE_SHA="+r.base, "MG_HEAD_SHA="+r.added)
	if code != 0 || out != "mode=range\nrange="+r.base+".."+r.added+"\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
	if _, code = runRangeHelper(t, r.repo, "EVENT_NAME=merge_group", "MG_BASE_SHA="+strings.Repeat("a", 40), "MG_HEAD_SHA="+r.added); code != 2 {
		t.Fatalf("a merge group with an unknown base: exit code = %d, want 2", code)
	}
}

// The workflow's helper says what each event must read.

func rangeHelper(t *testing.T) string {
	t.Helper()
	path, err := filepath.Abs("../../.github/scripts/new-commits-range.sh")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func runRangeHelper(t *testing.T, repo string, env ...string) (string, int) {
	t.Helper()
	cmd := launchtest.Command(t, rangeHelper(t))
	cmd.Dir = repo
	cmd.Env = append(withoutDenylistEnv(), env...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	return string(out), exitErr.ExitCode()
}

func TestRangeHelperPullRequestReadsBaseToHead(t *testing.T) {
	r := newRangeFixture(t)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=pull_request", "PR_BASE_SHA="+r.base, "PR_HEAD_SHA="+r.added)
	if code != 0 || out != "mode=range\nrange="+r.base+".."+r.added+"\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
}

func TestRangeHelperPullRequestWithAnUnknownCommitIsRefused(t *testing.T) {
	r := newRangeFixture(t)
	_, code := runRangeHelper(t, r.repo, "EVENT_NAME=pull_request", "PR_BASE_SHA="+strings.Repeat("a", 40), "PR_HEAD_SHA="+r.added)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
}

func TestRangeHelperPushReadsTheDeliveredRange(t *testing.T) {
	r := newRangeFixture(t)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+r.base, "SHA="+r.added, "DEFAULT_BRANCH=main")
	if code != 0 || out != "mode=range\nrange="+r.base+".."+r.added+"\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
}

func TestRangeHelperNewBranchFallsBackToTheDefaultBranch(t *testing.T) {
	r := newRangeFixture(t)
	git(t, r.repo, "update-ref", "refs/remotes/origin/main", r.base)
	zeros := strings.Repeat("0", 40)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+zeros, "SHA="+r.added, "DEFAULT_BRANCH=main")
	if code != 0 || out != "mode=range\nrange=origin/main.."+r.added+"\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
}

func TestRangeHelperFirstPushOfARepositoryReadsEverything(t *testing.T) {
	r := newRangeFixture(t)
	zeros := strings.Repeat("0", 40)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+zeros, "SHA="+r.added, "DEFAULT_BRANCH=main")
	if code != 0 || out != "mode=range\nrange="+r.added+"\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
}

func TestRangeHelperPushThatCannotBePlacedIsRefused(t *testing.T) {
	r := newRangeFixture(t)
	_, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=branch", "BEFORE="+strings.Repeat("b", 40), "SHA="+r.added, "DEFAULT_BRANCH=main")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2: a scan that cannot say what it covers must not pass", code)
	}
}

func TestRangeHelperTagPushScansTheTagMessage(t *testing.T) {
	r := newRangeFixture(t)
	out, code := runRangeHelper(t, r.repo, "EVENT_NAME=push", "REF_TYPE=tag", "SHA="+r.added)
	if code != 0 || out != "mode=tag\n" {
		t.Fatalf("exit code = %d, output:\n%s", code, out)
	}
}

func TestRangeHelperScheduledAndUnknownEventsRunTheFullAudit(t *testing.T) {
	r := newRangeFixture(t)
	for _, event := range []string{"schedule", "workflow_dispatch", "release"} {
		out, code := runRangeHelper(t, r.repo, "EVENT_NAME="+event)
		if code != 0 || out != "mode=history\n" {
			t.Errorf("%s: exit code = %d, output:\n%s", event, code, out)
		}
	}
}
