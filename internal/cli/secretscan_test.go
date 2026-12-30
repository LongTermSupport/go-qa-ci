package cli_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	osexec "os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/cli"
	"github.com/LongTermSupport/go-qa-ci/internal/faketool"
	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

const (
	// matched stands for the text a scanner matched: no output of the verb may hold it.
	matched = "value-that-must-never-be-printed"

	// reportOfOne is gitleaks' report of one finding.
	reportOfOne = `[{"RuleID":"some-rule","File":"dir/a.txt","StartLine":7,` +
		`"Commit":"0123456789abcdef0123456789abcdef01234567","Match":"` + matched + `","Secret":"` + matched + `"}]`

	foundCode = 3

	// wantLogOpts is what goes before the range in what gitleaks passes to git log.
	wantLogOpts = "--log-opts=--no-color --no-textconv --text --src-prefix=a/ --dst-prefix=go-qa-dst/ --diff-merges=remerge --root --pretty=medium --date=default --no-abbrev-commit --no-show-signature"
)

// scan runs `go-qa secret-scan` on root with the tools on PATH, installing none.
func scan(root string, args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = cli.RunWith(append([]string{"--root", root, "secret-scan"}, args...), &out, &errOut, nil)
	return code, out.String(), errOut.String()
}

// gitLogStart and gitLogEnd are what git's event trace says of a log gitleaks read to its end.
const (
	gitLogStart = `{"event":"start","sid":"s1","argv":["git","-C",".","log","-p","-U0"]}` + "\n"
	gitLogEnd   = `{"event":"exit","sid":"s1","code":0}` + "\n"
)

// fakeScanner stands in for a gitleaks whose git log ran to its end, unless spec says what it ran,
// and which finds nothing in the commit messages, unless spec says what it does with them.
func fakeScanner(t *testing.T, spec faketool.Spec) (logPath string) {
	t.Helper()
	if spec.GitTrace == "" {
		spec.GitTrace = gitLogStart + gitLogEnd
	}
	if spec.When == nil {
		spec.When = map[string]faketool.Spec{"dir": {Stdout: "[]"}}
	}
	return faketool.Install(t, "gitleaks", spec)
}

func TestSecretScanDoesNotPassUnlessGitRecordsThatTheLogEnded(t *testing.T) {
	for name, trace := range map[string]string{
		"no log at all":    `{"event":"start","sid":"s0","argv":["git","ls-remote"]}` + "\n",
		"a log, no end":    gitLogStart,
		"a failure status": gitLogStart + `{"event":"exit","sid":"s1","code":1}` + "\n",
		"a broken record":  gitLogStart + "not json\n",
	} {
		t.Run(name, func(t *testing.T) {
			faketool.Install(t, "gitleaks", faketool.Spec{Stdout: "[]", GitTrace: trace})
			code, out, errOut := scan(scanRepo(t))
			if code != 2 || !strings.Contains(errOut, "did not run") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// scanRepo is a module under git with one commit on main and one more on a branch; origin/main is
// the first of them and origin's default branch.
func scanRepo(t *testing.T) string {
	t.Helper()
	root := module(t, "")
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "base")
	gitIn(t, root, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitIn(t, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	gitIn(t, root, "switch", "-q", "-c", "change")
	writeIn(t, root, "a.txt", "a\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "change")
	return root
}

// oneCall is the arguments of the only run of the stand-in gitleaks.
func oneCall(t *testing.T, log string) []string {
	t.Helper()
	var scans [][]string
	for _, call := range faketool.Calls(t, log) {
		_, args, _ := strings.Cut(call, "\t")
		// The other calls scan commit messages.
		if fields := strings.Fields(args); len(fields) > 0 && fields[0] == "git" {
			scans = append(scans, fields)
		}
	}
	if len(scans) != 1 {
		t.Fatalf("gitleaks scanned the log as %q, want once", scans)
	}
	return scans[0]
}

func noCall(t *testing.T, log string) {
	t.Helper()
	if calls := faketool.Calls(t, log); len(calls) != 0 {
		t.Errorf("gitleaks ran: %q", calls)
	}
}

func TestSecretScanNamesRuleFileLineAndCommitAndNeverTheValue(t *testing.T) {
	fakeScanner(t, faketool.Spec{Code: foundCode, Stdout: reportOfOne})
	code, out, errOut := scan(scanRepo(t))
	if code != 1 || !strings.Contains(errOut, "some-rule at dir/a.txt:7 in commit 0123456789ab") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
	if strings.Contains(out+errOut, matched) {
		t.Errorf("the value was printed:\n%s%s", out, errOut)
	}
}

func TestSecretScanScansWhatTheBranchAddsWithTheScriptsFlags(t *testing.T) {
	log := fakeScanner(t, faketool.Spec{Stdout: "[]"})
	root := scanRepo(t)
	code, out, errOut := scan(root)
	if code != 0 || !strings.Contains(out, "clean (refs/remotes/origin/main..HEAD)") {
		t.Fatalf("got %d\n%s%s", code, out, errOut)
	}
	args := oneCall(t, log)
	for _, want := range []string{
		"git", "--no-banner", "--redact", "--ignore-gitleaks-allow", "--gitleaks-ignore-path", "--config",
	} {
		if !slices.Contains(args, want) {
			t.Errorf("no %q in the gitleaks arguments: %q", want, args)
		}
	}
	const logOpts = wantLogOpts + " refs/remotes/origin/main..HEAD"
	if !strings.Contains(strings.Join(args, " "), logOpts) {
		t.Errorf("no %q in the gitleaks arguments: %q", logOpts, args)
	}
	config := args[slices.Index(args, "--config")+1]
	if strings.HasPrefix(config, root) {
		t.Errorf("the configuration %s is read from the scanned repository", config)
	}
	if _, err := os.Stat(config); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the configuration %s is left behind: %v", config, err)
	}
}

func TestSecretScanTakesARangeOrEveryRef(t *testing.T) {
	for want, args := range map[string][]string{
		wantLogOpts + " main..change": {"--range", "main..change"},
		wantLogOpts + " --all":        {"--all"},
	} {
		log := fakeScanner(t, faketool.Spec{Stdout: "[]"})
		if code, out, errOut := scan(scanRepo(t), args...); code != 0 {
			t.Fatalf("%q: got %d\n%s%s", args, code, out, errOut)
		}
		if got := oneCall(t, log); !strings.Contains(strings.Join(got, " "), want) {
			t.Errorf("%q: no %q in %q", args, want, got)
		}
	}
}

func TestSecretScanPassesARangeThatHoldsNoCommitWithoutRunningGitleaks(t *testing.T) {
	log := faketool.Install(t, "gitleaks", faketool.Spec{})
	code, out, errOut := scan(scanRepo(t), "--range", "HEAD..HEAD")
	if code != 0 || !strings.Contains(out, "no commit in HEAD..HEAD") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
	noCall(t, log)
}

func TestSecretScanSaysItCouldNotRunAndNeverPasses(t *testing.T) {
	for name, spec := range map[string]faketool.Spec{
		"gitleaks failed":          {Code: 1, Stderr: "boom\n"},
		"another exit status":      {Code: 126, Stderr: "boom\n"},
		"a finding, no report":     {Code: foundCode},
		"a finding, empty report":  {Code: foundCode, Stdout: "[]"},
		"a finding, broken report": {Code: foundCode, Stdout: "not json"},
	} {
		t.Run(name, func(t *testing.T) {
			fakeScanner(t, spec)
			code, out, errOut := scan(scanRepo(t))
			if code != 2 || !strings.Contains(errOut, "did not run") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

func TestSecretScanRefusesWhatIsNotARangeItCanRead(t *testing.T) {
	for name, row := range map[string]struct {
		refusal string
		args    []string
	}{
		"an unknown revision": {"is not a range git can read", []string{"--range", "no-such-ref..HEAD"}},
		"an option":           {"is not a range: give one word", []string{"--range", "--all"}},
		"two words":           {"is not a range: give one word", []string{"--range", "HEAD~1..HEAD --all"}},
		"a range and all":     {"name different commits", []string{"--range", "HEAD~1..HEAD", "--all"}},
		"an argument":         {"unexpected argument", []string{"HEAD~1..HEAD"}},
	} {
		t.Run(name, func(t *testing.T) {
			log := faketool.Install(t, "gitleaks", faketool.Spec{Stdout: "[]"})
			code, out, errOut := scan(scanRepo(t), row.args...)
			if code != 2 || !strings.Contains(errOut, row.refusal) {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
			noCall(t, log)
		})
	}
}

func TestSecretScanAsksForARangeWhereOriginNamesNoDefaultBranch(t *testing.T) {
	log := faketool.Install(t, "gitleaks", faketool.Spec{Stdout: "[]"})
	root := scanRepo(t)
	gitIn(t, root, "symbolic-ref", "--delete", "refs/remotes/origin/HEAD")
	code, out, errOut := scan(root)
	if code != 2 || !strings.Contains(errOut, "--range") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
	noCall(t, log)
}

func TestSecretScanRefusesASuppressionFileAsTheScriptDoes(t *testing.T) {
	for _, name := range []string{".gitleaks.toml", ".gitleaksignore"} {
		log := faketool.Install(t, "gitleaks", faketool.Spec{Stdout: "[]"})
		root := scanRepo(t)
		writeIn(t, root, name, "x\n")
		code, out, errOut := scan(root)
		if code != 2 || !strings.Contains(errOut, name) {
			t.Errorf("%s: got %d\n%s%s", name, code, out, errOut)
		}
		noCall(t, log)
	}
}

// madeUpToken has the shape of a forge's access token and is assembled here, so no source line
// holds one.
func madeUpToken() string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	var body strings.Builder
	for i := range 36 {
		body.WriteByte(alphabet[(i*17+5)%len(alphabet)])
	}
	return "gh" + "p_" + body.String()
}

// The stand-in proves what the verb does with gitleaks' answers; this proves the answers are the
// ones the pinned gitleaks gives.
func TestSecretScanWithTheRealGitleaks(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	if code, out, errOut := scan(root); code != 0 {
		t.Fatalf("a clean change: got %d\n%s%s", code, out, errOut)
	}
	value := madeUpToken()
	writeIn(t, root, "b.txt", "one\n"+value+"\n")
	gitIn(t, root, "add", ".")
	gitIn(t, root, "commit", "-q", "-m", "add b")
	code, out, errOut := scan(root)
	if code != 1 || !strings.Contains(errOut, "github-pat at b.txt:2 in commit ") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
	if strings.Contains(out+errOut, value) {
		t.Error("the value was printed")
	}
}

// gitleaks reads what git log prints, so a developer's own diff settings must not change that.
func TestSecretScanWithTheRealGitleaksReadsPastTheUsersDiffSettings(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, settings := range map[string][][]string{
		"colour always forced": {{"config", "color.ui", "always"}},
		"a textconv driver":    {{"config", "diff.hide.textconv", "true"}},
		"no diff prefixes":     {{"config", "diff.noprefix", "true"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			writeIn(t, root, ".git/info/attributes", "*.txt diff=hide\n")
			for _, setting := range settings {
				gitIn(t, root, setting...)
			}
			writeIn(t, root, "dir/b.txt", "one\n"+madeUpToken()+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "add b")
			code, out, errOut := scan(root)
			if code != 1 || !strings.Contains(errOut, "github-pat at dir/b.txt:2 in commit ") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// gitleaks logs what git wrote to stderr, stops reading and still reports nothing found, so such a
// scan read an unknown part of the range.
func TestSecretScanDoesNotPassAScanThatGitComplainedIn(t *testing.T) {
	faketool.Install(t, "gitleaks", faketool.Spec{Stdout: "[]", Stderr: "6:00AM ERR [git] fatal: boom\n"})
	code, out, errOut := scan(scanRepo(t))
	if code != 2 || !strings.Contains(errOut, "did not run") || !strings.Contains(errOut, "fatal: boom") {
		t.Errorf("got %d\n%s%s", code, out, errOut)
	}
}

func TestSecretScanWithTheRealGitleaksDoesNotPassWhenGitLogFails(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, breakLog := range map[string]func(t *testing.T, root string){
		// Any git older than the options the verb passes fails in this way, at once.
		"git refuses to start": func(t *testing.T, root string) {
			t.Helper()
			gitIn(t, root, "config", "diff.algorithm", "no-such-algorithm")
		},
		"an object is missing": func(t *testing.T, root string) {
			t.Helper()
			// The blob of the file the branch adds, whose content is "a\n".
			const blob = "78981922613b2afb6025042ff6bd878ac1994e85"
			if err := os.Remove(filepath.Join(root, ".git", "objects", blob[:2], blob[2:])); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			breakLog(t, root)
			code, out, errOut := scan(root)
			if code != 2 || !strings.Contains(errOut, "did not run") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// writeExecutable writes a new file only its owner can use: created at 0600, then made executable
// on the open file, so no directive silences a permission finding.
func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.OpenFile(filepath.Base(path), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(errors.Join(err, root.Close()))
	}
	_, writeErr := f.WriteString(content)
	if err := errors.Join(writeErr, f.Chmod(0o700), f.Close(), root.Close()); err != nil {
		t.Fatal(err)
	}
}

// A git log that is killed, or ends in failure, without a word leaves gitleaks an output that
// merely stops, which it reads as the end.
func TestSecretScanWithTheRealGitleaksDoesNotPassWhenGitLogDiesSilently(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	realGit, err := osexec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, ending := range map[string]string{
		"killed before it writes": `kill -9 $$`,
		// The reader takes the start and goes, so git dies while writing, and the stand-in ends
		// as if all were well.
		"killed part-way through the log": `"` + realGit + `" "$@" | head -c 100; exit 0`,
		"a failure status":                `exit 1`,
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			// Far more than a pipe holds.
			writeIn(t, root, "big.txt", strings.Repeat("a line of no interest\n", 200_000))
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "big")
			bin := t.TempDir()
			script := "#!/bin/sh\ncase \" $* \" in *\" log -p \"*) " + ending + " ;; esac\nexec \"" + realGit + "\" \"$@\"\n"
			writeExecutable(t, filepath.Join(bin, "git"), script)
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			code, out, errOut := scan(root)
			if code != 2 || !strings.Contains(errOut, "did not run") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// percentEncoded is text with every byte written as %XX, which gitleaks decodes as it scans.
func percentEncoded(text string) string {
	var out strings.Builder
	for i := range len(text) {
		fmt.Fprintf(&out, "%%%02X", text[i])
	}
	return out.String()
}

// What a committed file says must not decide whether the scan ran, nor reach the output, however
// gitleaks decodes it.
func TestSecretScanWithTheRealGitleaksDoesNotTakeAFilesWordsForGitleaksOwn(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	const word = "zzplaceholderword"
	for name, marker := range map[string]string{
		"git's complaint": "ERR [git] ",
		"an aborted git":  "DBG command aborted ",
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			writeIn(t, root, "note.txt", percentEncoded(marker+word)+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "note")
			code, out, errOut := scan(root)
			if code != 0 || strings.Contains(out+errOut, word) {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

func TestSecretScanSaysWhichMergesItCannotRead(t *testing.T) {
	const note = "1 merge(s) of more than two parents"
	for _, args := range [][]string{nil, {"--all"}} {
		fakeScanner(t, faketool.Spec{Stdout: "[]"})
		root := scanRepo(t)
		for _, side := range []string{"one", "two"} {
			gitIn(t, root, "switch", "-q", "-c", side, "main")
			writeIn(t, root, side+".txt", side+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", side)
		}
		gitIn(t, root, "switch", "-q", "change")
		gitIn(t, root, "merge", "-q", "--no-ff", "-m", "three parents", "one", "two")
		code, out, errOut := scan(root, args...)
		if code != 0 || !strings.Contains(errOut, note) {
			t.Errorf("%q: got %d\n%s%s", args, code, out, errOut)
		}
	}
}

// git prints no lines of a file it takes for binary, by its content or by an attribute.
func TestSecretScanWithTheRealGitleaksReadsFilesGitTakesForBinary(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	for name, row := range map[string]struct{ file, first string }{
		// Not .bin: gitleaks' own rules skip that path, whatever it holds.
		"a NUL byte in the file":     {"dir/a.raw", "\x00one\n"},
		"marked -diff by attributes": {"dir/a.dat", "one\n"},
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			writeIn(t, root, ".git/info/attributes", "*.dat -diff\n")
			writeIn(t, root, row.file, row.first+madeUpToken()+"\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "add it")
			code, out, errOut := scan(root)
			if code != 1 || !strings.Contains(errOut, "github-pat at "+row.file+":2 in commit ") {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
		})
	}
}

// git notes a conflict over a deleted file even where the merge keeps the file as it was, and then
// prints no lines of it. The commit printed next must keep its own name.
func TestSecretScanWithTheRealGitleaksNamesTheCommitAfterANoteThatHasNoLines(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	root := scanRepo(t)
	head := func() string {
		out, headErr := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
		if headErr != nil {
			t.Fatal(headErr)
		}
		return string(out[:12])
	}
	commit := func(message string) string {
		gitIn(t, root, "add", "-A")
		gitIn(t, root, "commit", "-q", "-m", message)
		return head()
	}
	// The file's name holds the word that begins a commit, and git's note names the file.
	writeIn(t, root, "commit.txt", "base\n")
	commit("add it")
	gitIn(t, root, "switch", "-q", "-c", "side")
	gitIn(t, root, "rm", "-q", "commit.txt")
	commit("delete it")
	gitIn(t, root, "switch", "-q", "change")
	writeIn(t, root, "commit.txt", "changed\n")
	writeIn(t, root, "early.txt", "one\n"+madeUpToken()+"\n")
	changed := commit("change it")
	gitIn(t, root, "merge", "-q", "-s", "ours", "--no-ff", "--no-commit", "side")
	gitIn(t, root, "commit", "-q", "-m", "merge")
	// The row is about the commit git log prints straight after the merge's note.
	order, err := launchtest.Command(t, "git", "-C", root, "log", "-2", "--format=%s").Output()
	if err != nil || string(order) != "merge\nchange it\n" {
		t.Fatalf("git log prints %q first (%v)", order, err)
	}
	code, out, errOut := scan(root)
	for _, want := range []string{
		"github-pat at early.txt:2 in commit " + changed,
		"1 finding(s)",
	} {
		if code != 1 || !strings.Contains(errOut, want) {
			t.Errorf("no %q: got %d\n%s%s", want, code, out, errOut)
		}
	}
}

// git log prints no diff for a merge unless asked, and a merge can add lines of its own.
func TestSecretScanWithTheRealGitleaksReadsWhatAMergeItselfAdds(t *testing.T) {
	_, err := osexec.LookPath("gitleaks")
	tooltest.Require(t, "gitleaks", err)
	added := []string{"merge", "-q", "--no-ff", "--no-commit", "side"}
	// Where both branches add one file, merging them again conflicts and the merge holds a
	// resolution.
	resolved := []string{"merge", "-q", "-s", "ours", "--no-ff", "--no-commit", "side"}
	for name, row := range map[string]struct {
		conflict string   // added by both branches
		tokens   []string // the files the merge itself writes a token into
		merge    []string
	}{
		// A folder really called b keeps its name.
		"a file added by the merge": {"", []string{"b/m.txt"}, added},
		"a resolved conflict":       {"c.txt", []string{"c.txt"}, resolved},
		// The other name git's prefix could be read as is a file of the commit too.
		"a resolved conflict beside a file of the same name under b": {"c.txt", []string{"c.txt", "b/c.txt"}, resolved},
		// git's note on the conflict names the file, and the file's name holds the word that begins
		// a commit; so does what follows it in that commit.
		"a resolved conflict in a file named for a commit": {"commit.txt", []string{"commit.txt", "z.txt"}, resolved},
	} {
		t.Run(name, func(t *testing.T) {
			root := scanRepo(t)
			gitIn(t, root, "switch", "-q", "-c", "side", "main")
			writeIn(t, root, "c.txt", "side\n")
			writeIn(t, root, "commit.txt", "side\n")
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "side")
			gitIn(t, root, "switch", "-q", "change")
			if row.conflict != "" {
				writeIn(t, root, row.conflict, "change\n")
				gitIn(t, root, "add", ".")
				gitIn(t, root, "commit", "-q", "-m", "change it")
			}
			gitIn(t, root, row.merge...)
			for _, file := range row.tokens {
				writeIn(t, root, file, "one\n"+madeUpToken()+"\n")
			}
			gitIn(t, root, "add", ".")
			gitIn(t, root, "commit", "-q", "-m", "merge")
			head, err := launchtest.Command(t, "git", "-C", root, "rev-parse", "HEAD").Output()
			if err != nil {
				t.Fatal(err)
			}
			code, out, errOut := scan(root)
			if code != 1 || !strings.Contains(errOut, fmt.Sprintf("%d finding(s)", len(row.tokens))) {
				t.Errorf("got %d\n%s%s", code, out, errOut)
			}
			for _, file := range row.tokens {
				want := "github-pat at " + file + ":2 in commit " + string(head[:12])
				if !strings.Contains(errOut, want) {
					t.Errorf("no %q in\n%s", want, errOut)
				}
			}
		})
	}
}
