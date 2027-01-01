package scripts_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/LongTermSupport/go-qa-ci/internal/launch/launchtest"
)

const (
	listName    = "public-safety-denylist"
	listContent = "first-term\nsecond-term"
	warningText = "::warning::"
	scanStub    = "#!/usr/bin/env bash\nprintf '%s\\n' \"$*\" >> \"${STUB_LOG}\"\n"
	rangeStub   = "#!/usr/bin/env bash\nprintf 'mode=range\\nrange=a..b\\n'\n"
)

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// readIn reads a file through a filesystem rooted at its own directory.
func readIn(path string) ([]byte, error) {
	return fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := readIn(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// writeExecutable writes a file only its owner can touch and makes it executable: created at 0600,
// then chmod on the open file, so no directive silences a permission finding.
func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.OpenFile(filepath.Base(path), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(errors.Join(err, root.Close()))
	}
	_, writeErr := f.WriteString(content)
	chmodErr := f.Chmod(0o700)
	if closeErr := errors.Join(f.Close(), root.Close()); writeErr != nil || chmodErr != nil ||
		closeErr != nil {
		t.Fatal(errors.Join(writeErr, chmodErr, closeErr))
	}
}

// runtimeDirs is a runner temp directory and the GITHUB_ENV file of a run.
type runtimeDirs struct{ temp, githubEnv string }

func newRuntimeDirs(t *testing.T) runtimeDirs {
	t.Helper()
	temp := t.TempDir()
	githubEnv := filepath.Join(temp, "github-env")
	writeFile(t, githubEnv, "")
	return runtimeDirs{temp: temp, githubEnv: githubEnv}
}

// baseEnv is the inherited environment without the variables the runs under test decide.
func baseEnv(drop ...string) []string {
	var kept []string
	for _, entry := range os.Environ() {
		dropped := false
		for _, name := range drop {
			if strings.HasPrefix(entry, name+"=") {
				dropped = true
			}
		}
		if !dropped {
			kept = append(kept, entry)
		}
	}
	return kept
}

func exitCode(t *testing.T, err error) int {
	t.Helper()
	if err == nil {
		return 0
	}
	exitErr, isExit := errors.AsType[*exec.ExitError](err)
	if !isExit {
		t.Fatal(err)
	}
	return exitErr.ExitCode()
}

// withRuntime is the environment of a run on a runner: its temp directory and GITHUB_ENV file,
// then the entries the test decides.
func withRuntime(dirs runtimeDirs, env ...string) []string {
	drop := []string{
		"DENYLIST", "DENYLIST_REQUIRED", "RUNNER_TEMP", "GITHUB_ENV",
		"EVENT_NAME", "PR_HEAD_REPO", "PR_BASE_REPO",
	}
	return append(baseEnv(drop...),
		append([]string{"RUNNER_TEMP=" + dirs.temp, "GITHUB_ENV=" + dirs.githubEnv}, env...)...)
}

// writeDenylist runs the script that writes the denylist with the given environment entries.
func writeDenylist(t *testing.T, dirs runtimeDirs, env ...string) (string, int) {
	t.Helper()
	cmd := launchtest.Command(t, repoFile(t, ".github/scripts/write-denylist.sh"))
	cmd.Env = withRuntime(dirs, env...)
	out, err := cmd.CombinedOutput()
	return string(out), exitCode(t, err)
}

func assertWarnsAndWritesNoList(t *testing.T, dirs runtimeDirs, out string, code int) {
	t.Helper()
	if code != 0 || !strings.Contains(out, warningText) {
		t.Errorf("exit %d, want 0 and %q in\n%s", code, warningText, out)
	}
	if strings.Contains(readFile(t, dirs.githubEnv), "GQACI_DENYLIST") {
		t.Errorf("a later step is told of a list that was not written")
	}
	if _, err := os.Stat(filepath.Join(dirs.temp, listName)); err == nil {
		t.Errorf("a list file was written for an empty secret")
	}
}

func TestAnEmptyDenylistWarnsAndPasses(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST=")
	assertWarnsAndWritesNoList(t, dirs, out, code)
}

func TestAnUnsetDenylistWarnsAndPasses(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs)
	assertWarnsAndWritesNoList(t, dirs, out, code)
}

// pin: passes before and after. A list with terms is written privately and named for later steps.
func TestANonEmptyDenylistIsWrittenAndNamed(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST="+listContent)
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	path := filepath.Join(dirs.temp, listName)
	if got := strings.TrimSpace(readFile(t, path)); got != listContent {
		t.Errorf("list holds %q, want %q", got, listContent)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("list mode %v, %v, want 0600", info, err)
	}
	if !strings.Contains(readFile(t, dirs.githubEnv), "GQACI_DENYLIST="+path) {
		t.Errorf("GITHUB_ENV does not name the list")
	}
}

// pin: passes before and after. A secret that holds no term but is not empty is still written and
// named, so the scan runs and refuses it.
func TestADenylistWithoutTermsIsStillWrittenForTheScanToRefuse(t *testing.T) {
	for name, content := range map[string]string{
		"only a comment": "# only a comment",
		"only spaces":    "   ",
	} {
		t.Run(name, func(t *testing.T) {
			dirs := newRuntimeDirs(t)
			out, code := writeDenylist(t, dirs, "DENYLIST="+content)
			if code != 0 || strings.Contains(out, warningText) {
				t.Fatalf("exit %d, want 0 and no %q in\n%s", code, warningText, out)
			}
			path := filepath.Join(dirs.temp, listName)
			if got := readFile(t, path); got != content+"\n" {
				t.Errorf("list holds %q, want %q", got, content+"\n")
			}
			if !strings.Contains(readFile(t, dirs.githubEnv), "GQACI_DENYLIST="+path) {
				t.Errorf("GITHUB_ENV does not name the list")
			}
		})
	}
}

func assertFailsAndWritesNoList(t *testing.T, dirs runtimeDirs, out string, code int) {
	t.Helper()
	if code == 0 || !strings.Contains(out, "::error::") ||
		!strings.Contains(out, "is required and is empty or not set") {
		t.Errorf("exit %d, want a failure that says the list is required, got\n%s", code, out)
	}
	if strings.Contains(readFile(t, dirs.githubEnv), "GQACI_DENYLIST") {
		t.Errorf("a later step is told of a list that was not written")
	}
}

func TestARequiredDenylistThatIsEmptyFails(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST=", "DENYLIST_REQUIRED=true")
	assertFailsAndWritesNoList(t, dirs, out, code)
}

func TestARequiredDenylistThatIsUnsetFails(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST_REQUIRED=true")
	assertFailsAndWritesNoList(t, dirs, out, code)
}

// pin: passes before and after. Saying the list is not required is the same as saying nothing.
func TestAnEmptyDenylistThatIsNotRequiredWarnsAndPasses(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST=", "DENYLIST_REQUIRED=false")
	assertWarnsAndWritesNoList(t, dirs, out, code)
}

// pin: passes before and after.
func TestARequiredDenylistThatIsPresentIsWritten(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST="+listContent, "DENYLIST_REQUIRED=true")
	if code != 0 || !strings.Contains(readFile(t, dirs.githubEnv), "GQACI_DENYLIST=") {
		t.Errorf("exit %d, want 0 and a named list\n%s", code, out)
	}
}

// requiredRun is a run that requires the list and has none, for an event between two repositories.
func requiredRun(t *testing.T, event, head, base string) (runtimeDirs, string, int) {
	t.Helper()
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST=", "DENYLIST_REQUIRED=true",
		"EVENT_NAME="+event, "PR_HEAD_REPO="+head, "PR_BASE_REPO="+base)
	return dirs, out, code
}

// A pull request from a fork receives no secrets, so requiring the list cannot apply to it.
func TestAPullRequestFromAForkWarnsAndPassesThoughTheListIsRequired(t *testing.T) {
	for name, head := range map[string]string{"a fork": "other/repo", "a deleted fork": ""} {
		t.Run(name, func(t *testing.T) {
			dirs, out, code := requiredRun(t, "pull_request", head, "owner/repo")
			assertWarnsAndWritesNoList(t, dirs, out, code)
		})
	}
}

// pin: everything that is not a fork's pull request fails. Dependabot's pull requests come from the
// repository itself, and pull_request_target receives the secrets.
func TestARunThatIsNotAForksPullRequestFailsWithoutTheRequiredList(t *testing.T) {
	for name, run := range map[string]struct{ event, head, base string }{
		"a pull request within the repository": {"pull_request", "owner/repo", "owner/repo"},
		"pull_request_target from a fork":      {"pull_request_target", "other/repo", "owner/repo"},
		"a push":                               {"push", "", ""},
		"no base repository to compare with":   {"pull_request", "other/repo", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dirs, out, code := requiredRun(t, run.event, run.head, run.base)
			assertFailsAndWritesNoList(t, dirs, out, code)
		})
	}
}

// A value that is neither true nor false is not read as false.
func TestARequirementThatIsNeitherTrueNorFalseFails(t *testing.T) {
	dirs := newRuntimeDirs(t)
	out, code := writeDenylist(t, dirs, "DENYLIST="+listContent, "DENYLIST_REQUIRED=yes")
	if code == 0 || !strings.Contains(out, "::error::") {
		t.Errorf("exit %d, want a failure\n%s", code, out)
	}
}

// reusableWorkflow is the parts of the reusable public safety workflow the tests read.
type reusableWorkflow struct {
	On struct {
		WorkflowCall struct {
			Inputs map[string]struct {
				Type    string `yaml:"type"`
				Default any    `yaml:"default"`
			} `yaml:"inputs"`
		} `yaml:"workflow_call"`
	} `yaml:"on"`
	Jobs map[string]struct {
		If    string `yaml:"if"`
		Steps []struct {
			ID  string            `yaml:"id"`
			If  string            `yaml:"if"`
			Run string            `yaml:"run"`
			Env map[string]string `yaml:"env"`
		} `yaml:"steps"`
	} `yaml:"jobs"`
}

func TestRequiringTheListIsAnInputThatIsOffByDefaultAndReachesTheGate(t *testing.T) {
	workflow := loadReusableWorkflow(t)
	input, declared := workflow.On.WorkflowCall.Inputs["require-private-terms"]
	if !declared || input.Type != "boolean" || input.Default != false {
		t.Errorf("input require-private-terms = %+v (declared %v), want a boolean, default false",
			input, declared)
	}
	for _, step := range workflow.Jobs["denylist"].Steps {
		if step.ID == "gate" {
			for name, want := range map[string]string{
				"DENYLIST_REQUIRED": "${{ inputs.require-private-terms }}",
				"EVENT_NAME":        "${{ github.event_name }}",
				"PR_HEAD_REPO":      "${{ github.event.pull_request.head.repo.full_name }}",
				"PR_BASE_REPO":      "${{ github.event.pull_request.base.repo.full_name }}",
			} {
				if got := step.Env[name]; got != want {
					t.Errorf("the gate step's %s is %q, want %q", name, got, want)
				}
			}
			return
		}
	}
	t.Fatal("the denylist job has no step with the id gate")
}

func TestTheGateStepWithARequiredEmptyListFailsAndRunsNoScan(t *testing.T) {
	run := runGate(t, "DENYLIST=", "DENYLIST_REQUIRED=true")
	if run.code == 0 || len(run.calls) != 0 ||
		!strings.Contains(run.out, "is required and is empty or not set") {
		t.Errorf("exit %d, scans %v, want a failure and no scan\n%s", run.code, run.calls, run.out)
	}
}

func loadReusableWorkflow(t *testing.T) reusableWorkflow {
	t.Helper()
	var workflow reusableWorkflow
	data := readFile(t, repoFile(t, ".github/workflows/reusable-public-safety.yml"))
	if err := yaml.Unmarshal([]byte(data), &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow
}

// gateStep is the run text of the step of the denylist job that scans with the list.
func gateStep(t *testing.T) string {
	t.Helper()
	for _, step := range loadReusableWorkflow(t).Jobs["denylist"].Steps {
		if step.ID == "gate" {
			return step.Run
		}
	}
	t.Fatal("the denylist job has no step with the id gate")
	return ""
}

// In this repository's own workflow each scan is a step of its own, so each needs the condition.
func TestEveryOwnWorkflowScanIsConditionalOnAWrittenList(t *testing.T) {
	var workflow reusableWorkflow
	data := readFile(t, repoFile(t, ".github/workflows/public-safety.yml"))
	if err := yaml.Unmarshal([]byte(data), &workflow); err != nil {
		t.Fatal(err)
	}
	scans := 0
	for name, job := range workflow.Jobs {
		for _, step := range job.Steps {
			if !strings.Contains(step.Run, "public-safety-scan.sh") {
				continue
			}
			scans++
			if !strings.Contains(step.If, "env.GQACI_DENYLIST != ''") {
				t.Errorf("job %q scans without the condition on the list: %q", name, step.Run)
			}
		}
	}
	if scans == 0 {
		t.Fatal("no scan step found")
	}
}

// gateRun is the gate step run as the workflow runs it, with the scan scripts replaced by stubs
// that record their arguments, and the script that writes the list left real.
type gateRun struct {
	out   string
	code  int
	calls []string
}

func runGate(t *testing.T, env ...string) gateRun {
	t.Helper()
	return runGateWith(t, readFile(t, repoFile(t, ".github/scripts/write-denylist.sh")), env...)
}

// runGateWith is runGate over another script, as a go-qa-ci-ref of another age would bring.
func runGateWith(t *testing.T, listScript string, env ...string) gateRun {
	t.Helper()
	dirs := newRuntimeDirs(t)
	work := t.TempDir()
	calls := filepath.Join(dirs.temp, "scan-calls")
	writeExecutable(t, filepath.Join(work, ".go-qa-ci", "scripts", "public-safety-scan.sh"), scanStub)
	writeExecutable(t, filepath.Join(work, ".go-qa-ci", ".github", "scripts", "new-commits-range.sh"),
		rangeStub)
	writeExecutable(t, filepath.Join(work, ".go-qa-ci", ".github", "scripts", "write-denylist.sh"),
		listScript)
	cmd := launchtest.Command(t, "bash", "-c", gateStep(t))
	cmd.Dir = work
	cmd.Env = withRuntime(dirs, append([]string{
		"STUB_LOG=" + calls, "EVENT_NAME=push", "SKIP_COMMITS=",
		"SKIP_COMMITS_FILE=", "REF_NAME=main", "PR_TITLE=", "PR_BODY=",
	}, env...)...)
	out, err := cmd.CombinedOutput()
	run := gateRun{out: string(out), code: exitCode(t, err)}
	// No calls file means no scan ran.
	switch data, readErr := readIn(calls); {
	case readErr == nil:
		run.calls = strings.Split(strings.TrimSpace(string(data)), "\n")
	case !errors.Is(readErr, fs.ErrNotExist):
		t.Fatal(readErr)
	}
	return run
}

func TestTheGateStepWithAnEmptyListWarnsAndRunsNoScan(t *testing.T) {
	run := runGate(t, "DENYLIST=")
	if run.code != 0 || !strings.Contains(run.out, warningText) || len(run.calls) != 0 {
		t.Errorf("exit %d, scans %v, want 0, a warning, no scan\n%s", run.code, run.calls, run.out)
	}
}

// olderListScript stands for the script of a go-qa-ci-ref from before the list could be required.
const olderListScript = "#!/usr/bin/env bash\necho '::warning::no list, so no scan'\n"

func TestRequiringTheListOfARefThatCannotRequireItFails(t *testing.T) {
	run := runGateWith(t, olderListScript, "DENYLIST=", "DENYLIST_REQUIRED=true")
	if run.code == 0 || len(run.calls) != 0 ||
		!strings.Contains(run.out, "needs a go-qa-ci-ref that knows it") {
		t.Errorf("exit %d, scans %v, want a failure naming the ref\n%s", run.code, run.calls, run.out)
	}
}

// pin: passes before and after. A caller that requires nothing may use an older ref.
func TestAnOlderRefStillRunsWhereTheListIsNotRequired(t *testing.T) {
	run := runGateWith(t, olderListScript, "DENYLIST=", "DENYLIST_REQUIRED=false")
	if run.code != 0 {
		t.Errorf("exit %d, want 0\n%s", run.code, run.out)
	}
}

// pin: passes before and after. With a list every scan runs, in order.
func TestTheGateStepWithAListRunsEveryScanInOrder(t *testing.T) {
	run := runGate(t, "DENYLIST="+listContent)
	want := []string{"--tree", "--range a..b"}
	if run.code != 0 || strings.Join(run.calls, "|") != strings.Join(want, "|") {
		t.Errorf("exit %d, scans %v, want %v\n%s", run.code, run.calls, want, run.out)
	}
}

// pin: passes before and after. No step outside the denylist job is conditional on the list, so a
// missing list cannot silence the scans that do not use it.
func TestNoStepOutsideTheDenylistJobIsConditionalOnTheList(t *testing.T) {
	for name, job := range loadReusableWorkflow(t).Jobs {
		if name == "denylist" {
			continue
		}
		conditions := []string{job.If}
		for _, step := range job.Steps {
			conditions = append(conditions, step.If)
		}
		for _, condition := range conditions {
			lower := strings.ToLower(condition)
			if strings.Contains(lower, "denylist") || strings.Contains(lower, "private_terms") {
				t.Errorf("job %q has a condition on the list: %q", name, condition)
			}
		}
	}
}
