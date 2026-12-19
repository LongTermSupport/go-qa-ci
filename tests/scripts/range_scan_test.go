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

func TestTheSkipListIsRefusedForARange(t *testing.T) {
	r := newRangeFixture(t)
	env := []string{"GQACI_DENYLIST=" + r.denylist, skipEnv + skipList(r.base+" # old")}
	out, code := scanWith(t, r.repo, scanOptions{env: env}, "--range", r.base+".."+r.added)
	if code != 2 {
		t.Fatalf("a skip list with --range: exit code = %d, want 2\n%s", code, out)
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
	for _, event := range []string{"schedule", "workflow_dispatch", "merge_group"} {
		out, code := runRangeHelper(t, r.repo, "EVENT_NAME="+event)
		if code != 0 || out != "mode=history\n" {
			t.Errorf("%s: exit code = %d, output:\n%s", event, code, out)
		}
	}
}
