package scripts_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

// The history skip: an owner-approved list of full commit shas whose PATCH the history scan does
// not read (their message, identities and everything else are still scanned, and so is every
// other commit). The list is GQACI_HISTORY_SKIP_COMMITS, its own text, and nothing else exempts
// anything.

const skipEnv = "GQACI_HISTORY_SKIP_COMMITS="
const skipFileEnv = "GQACI_HISTORY_SKIP_COMMITS_FILE="

// skipFixture is a history of three commits: a clean one, one whose patch adds the planted term,
// and one that removes it again (its patch shows the term too).
type skipFixture struct {
	fixture
	clean, leak, removal string
}

func revParse(t *testing.T, dir, rev string) string {
	t.Helper()
	cmd := launchtest.Command(t, "git", "rev-parse", rev)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git rev-parse %s: %v", rev, err)
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, repo, name, content, message string) string {
	t.Helper()
	writeFile(t, filepath.Join(repo, name), content)
	git(t, repo, "add", name)
	git(t, repo, "commit", "-q", "-m", message)
	return revParse(t, repo, "HEAD")
}

func newSkipFixture(t *testing.T) skipFixture {
	t.Helper()
	f := newFixture(t)
	s := skipFixture{fixture: f}
	s.clean = commitFile(t, f.repo, "notes.txt", "first line\n", "clean subject")
	s.leak = commitFile(t, f.repo, "old.txt", "has "+plantedTerm+" here\n", "add old file")
	git(t, f.repo, "rm", "-q", "old.txt")
	git(t, f.repo, "commit", "-q", "-m", "remove old file")
	s.removal = revParse(t, f.repo, "HEAD")
	return s
}

func skipList(entries ...string) string {
	return strings.Join(entries, "\n") + "\n"
}

func scanHistoryWithSkip(t *testing.T, s skipFixture, list string, extraEnv ...string) (string, int) {
	t.Helper()
	env := append([]string{"GQACI_DENYLIST=" + s.denylist, skipEnv + list}, extraEnv...)
	return scanWith(t, s.repo, scanOptions{env: env}, "--history")
}

func TestHistoryWithoutASkipListStillFailsOnTheLeak(t *testing.T) {
	s := newSkipFixture(t)
	out, code := scan(t, s.repo, s.denylist, "--history")
	assertLeaksNothing(t, out, code, "history text line")
}

func TestListedCommitsPatchesAreSkippedAndCounted(t *testing.T) {
	s := newSkipFixture(t)
	list := skipList(s.leak+" # old leak", s.removal+" # the removal shows it too")
	out, code := scanHistoryWithSkip(t, s, list)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", code, out)
	}
	if !strings.Contains(out, "skipped the patch of 2 listed commits") {
		t.Errorf("the count of skipped commits is not printed:\n%s", out)
	}
	for _, sha := range []string{s.leak, s.removal} {
		if !strings.Contains(out, sha) {
			t.Errorf("skipped commit %s is not named in the output:\n%s", sha, out)
		}
	}
}

func TestAnUnlistedCommitWithTheSameStringStillFails(t *testing.T) {
	s := newSkipFixture(t)
	commitFile(t, s.repo, "again.txt", "has "+plantedTerm+" again\n", "add it again")
	list := skipList(s.leak+" # old leak", s.removal+" # the removal")
	out, code := scanHistoryWithSkip(t, s, list)
	assertLeaksNothing(t, out, code, "history text line")
}

func TestOnlyTheListedCommitIsSkippedWhenOneOfTwoIsListed(t *testing.T) {
	s := newSkipFixture(t)
	out, code := scanHistoryWithSkip(t, s, skipList(s.leak+" # old leak"))
	if code != 1 {
		t.Fatalf("the removal commit shows the term and is not listed: exit code = %d, want 1\n%s", code, out)
	}
}

// The skip drops only the patch: the header lines (author, committer) of a listed commit are still
// scanned. The patch is clean here, so only the identity can trip the scan.
func TestAListedCommitsAuthorAndCommitterAreStillScanned(t *testing.T) {
	cases := map[string][]string{
		"author":    {"-c", "user.name=Clean Name", "commit", "-q", "--author=" + plantedTerm + " <a@example.com>", "-m", "listed"},
		"committer": {"-c", "user.name=" + plantedTerm, "commit", "-q", "--author=Clean Name <a@example.com>", "-m", "listed"},
	}
	for name, commit := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			commitFile(t, f.repo, "notes.txt", "first line\n", "clean subject")
			writeFile(t, filepath.Join(f.repo, "other.txt"), "nothing to see\n")
			git(t, f.repo, "add", "other.txt")
			git(t, f.repo, append([]string{}, commit...)...)
			listed := revParse(t, f.repo, "HEAD")
			s := skipFixture{fixture: f, leak: listed}
			out, code := scanHistoryWithSkip(t, s, skipList(listed+" # listed"))
			assertLeaksNothing(t, out, code, "history text line")
		})
	}
}

func TestAListedCommitsMessageAndIdentityAreStillScanned(t *testing.T) {
	f := newFixture(t)
	commitFile(t, f.repo, "notes.txt", "first line\n", "clean subject")
	writeFile(t, filepath.Join(f.repo, "old.txt"), "has "+plantedTerm+" here\n")
	git(t, f.repo, "add", "old.txt")
	git(t, f.repo, "commit", "-q", "-m", "subject names "+plantedTerm)
	leak := revParse(t, f.repo, "HEAD")
	s := skipFixture{fixture: f, leak: leak}
	out, code := scanHistoryWithSkip(t, s, skipList(leak+" # old leak"))
	assertLeaksNothing(t, out, code, "history text line")
}

// A message line that looks like a commit header must not make the scan skip anything: the
// boundaries the skip uses are a marker made fresh for each run, which no commit can know.
func TestACommitMessageCannotForgeASkippedCommitHeader(t *testing.T) {
	s := newSkipFixture(t)
	writeFile(t, filepath.Join(s.repo, "forged.txt"), "has "+plantedTerm+" forged\n")
	git(t, s.repo, "add", "forged.txt")
	git(t, s.repo, "commit", "-q", "-m", "innocent\n\ncommit "+s.leak+"\n\ndiff --git a/x b/x")
	list := skipList(s.leak+" # old leak", s.removal+" # the removal")
	out, code := scanHistoryWithSkip(t, s, list)
	assertLeaksNothing(t, out, code, "history text line")
}

func TestAMergeCommitListedIsSkippedForEveryParent(t *testing.T) {
	f := newFixture(t)
	commitFile(t, f.repo, "notes.txt", "first line\n", "clean subject")
	git(t, f.repo, "switch", "-q", "-c", "side")
	commitFile(t, f.repo, "side.txt", "side\n", "side work")
	git(t, f.repo, "switch", "-q", "-")
	commitFile(t, f.repo, "main.txt", "main\n", "main work")
	git(t, f.repo, "merge", "-q", "--no-ff", "--no-edit", "-m", "merge side", "side")
	writeFile(t, filepath.Join(f.repo, "notes.txt"), "first line\nhas "+plantedTerm+" in the merge\n")
	git(t, f.repo, "add", "notes.txt")
	git(t, f.repo, "commit", "-q", "--amend", "--no-edit")
	merge := revParse(t, f.repo, "HEAD")
	s := skipFixture{fixture: f, leak: merge}
	if out, code := scan(t, f.repo, f.denylist, "--history"); code != 1 {
		t.Fatalf("the merge shows the term: exit code = %d, want 1\n%s", code, out)
	}
	out, code := scanHistoryWithSkip(t, s, skipList(merge+" # merge with the leak"))
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", code, out)
	}
}

func TestMalformedSkipListsAreRefused(t *testing.T) {
	s := newSkipFixture(t)
	cases := map[string]string{
		"short sha":           skipList(s.leak[:12] + " # short"),
		"upper case sha":      skipList(strings.ToUpper(s.leak) + " # upper"),
		"no comment":          skipList(s.leak),
		"empty comment":       skipList(s.leak + " #"),
		"not a sha":           skipList("zzzz # not a sha"),
		"sha not in history":  skipList(strings.Repeat("a", 40) + " # nowhere"),
		"duplicate":           skipList(s.leak+" # once", s.leak+" # twice"),
		"extra words":         skipList(s.leak + " old leak # words before the comment"),
		"two shas on a line":  skipList(s.leak + " " + s.removal + " # two"),
		"a skip with a path":  skipList(s.leak + ":old.txt # a path is no exemption"),
		"a skip with a regex": skipList("^" + s.leak + " # an anchor"),
	}
	for name, list := range cases {
		t.Run(name, func(t *testing.T) {
			out, code := scanHistoryWithSkip(t, s, list)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (refused)\n%s", code, out)
			}
			if strings.Contains(out, plantedTerm) {
				t.Errorf("output republishes the term:\n%s", out)
			}
		})
	}
}

func TestBlankLinesAndCommentLinesInTheSkipListAreIgnored(t *testing.T) {
	s := newSkipFixture(t)
	list := "# why these are skipped\n\n" + s.leak + " # old leak\r\n   \n" + s.removal + " # the removal\n"
	out, code := scanHistoryWithSkip(t, s, list)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\n%s", code, out)
	}
}

func TestAnEmptySkipListChangesNothing(t *testing.T) {
	s := newSkipFixture(t)
	out, code := scanHistoryWithSkip(t, s, "\n")
	assertLeaksNothing(t, out, code, "history text line")
	if strings.Contains(out, "skipped the patch") {
		t.Errorf("an empty list must not report a skip:\n%s", out)
	}
}

func TestTheSkipListIsRefusedOutsideHistoryMode(t *testing.T) {
	s := newSkipFixture(t)
	list := skipList(s.leak + " # old leak")
	for _, mode := range []string{"--tree", "--staged"} {
		env := []string{"GQACI_DENYLIST=" + s.denylist, skipEnv + list}
		out, code := scanWith(t, s.repo, scanOptions{env: env}, mode)
		if code != 2 {
			t.Errorf("%s with a skip list: exit code = %d, want 2\n%s", mode, code, out)
		}
	}
}

func TestTheSkipListFileMustEqualTheListWhenItExists(t *testing.T) {
	s := newSkipFixture(t)
	list := skipList(s.leak+" # old leak", s.removal+" # the removal")
	record := filepath.Join(s.repo, "skip-commits.txt")

	// No file: the list alone is enough (the first landing, before the record is committed).
	if out, code := scanHistoryWithSkip(t, s, list, skipFileEnv+"skip-commits.txt"); code != 0 {
		t.Fatalf("no record file: exit code = %d, want 0\n%s", code, out)
	}
	// A file that equals the list, with CRLF and a trailing blank line, passes.
	writeFile(t, record, strings.ReplaceAll(list, "\n", "\r\n")+"\n")
	if out, code := scanHistoryWithSkip(t, s, list, skipFileEnv+"skip-commits.txt"); code != 0 {
		t.Fatalf("equal record file: exit code = %d, want 0\n%s", code, out)
	}
	// A file that adds a sha the list lacks is a PR editing its own exemption: refused.
	writeFile(t, record, list+s.clean+" # added by the change\n")
	if out, code := scanHistoryWithSkip(t, s, list, skipFileEnv+"skip-commits.txt"); code != 2 {
		t.Fatalf("record file with an extra sha: exit code = %d, want 2\n%s", code, out)
	}
	// A file that drops one is refused too.
	writeFile(t, record, skipList(s.leak+" # old leak"))
	if out, code := scanHistoryWithSkip(t, s, list, skipFileEnv+"skip-commits.txt"); code != 2 {
		t.Fatalf("record file missing a sha: exit code = %d, want 2\n%s", code, out)
	}
}

func TestTheSkipListFileWithoutAListIsRefused(t *testing.T) {
	s := newSkipFixture(t)
	writeFile(t, filepath.Join(s.repo, "skip-commits.txt"), skipList(s.leak+" # old leak"))
	env := []string{"GQACI_DENYLIST=" + s.denylist, skipFileEnv + "skip-commits.txt"}
	out, code := scanWith(t, s.repo, scanOptions{env: env}, "--history")
	if code != 2 {
		t.Fatalf("a record file with no list: exit code = %d, want 2 (the file alone exempts nothing)\n%s", code, out)
	}
}
