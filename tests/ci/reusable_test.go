package ci_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// reusable is the part of a workflow the reusable-workflow checks read.
type reusable struct {
	On struct {
		WorkflowCall struct {
			Inputs map[string]any `yaml:"inputs"`
		} `yaml:"workflow_call"`
	} `yaml:"on"`
	Jobs map[string]struct {
		RunsOn   string `yaml:"runs-on"`
		Strategy struct {
			Matrix map[string]any `yaml:"matrix"`
		} `yaml:"strategy"`
		Needs any            `yaml:"needs"`
		Uses  string         `yaml:"uses"`
		With  map[string]any `yaml:"with"`
		Steps []step         `yaml:"steps"`
	} `yaml:"jobs"`
}

var shaPinned = regexp.MustCompile(`@[0-9a-f]{40}( |$)`)

func readReusable(t *testing.T, name string) reusable {
	t.Helper()
	workflows, err := os.OpenRoot(filepath.Join("..", "..", ".github", "workflows"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := workflows.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := workflows.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	var w reusable
	if err = yaml.Unmarshal(data, &w); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return w
}

func reusableNames(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "reusable-*.yml"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("no reusable workflows: %v", err)
	}
	names := make([]string, len(paths))
	for i, p := range paths {
		names[i] = filepath.Base(p)
	}
	return names
}

// A reusable workflow is called with workflow_call, can be proved on a planted defect, and runs
// only actions pinned by commit.
func TestEveryReusableWorkflowIsCallableProvableAndPinned(t *testing.T) {
	for _, name := range reusableNames(t) {
		w := readReusable(t, name)
		if _, ok := w.On.WorkflowCall.Inputs["expect-failure"]; !ok {
			t.Errorf("%s has no expect-failure input, so its gate cannot be proved on a planted defect", name)
		}
		for jobName, j := range w.Jobs {
			for i, s := range j.Steps {
				if s.Uses != "" && !strings.HasPrefix(s.Uses, "./") && !shaPinned.MatchString(s.Uses) {
					t.Errorf("%s job %s step %d: %q is not pinned by commit SHA", name, jobName, i, s.Uses)
				}
			}
		}
	}
}

// Each reusable workflow is exercised on a clean consumer and on a planted defect by
// consumer-proof.yml: without both, a gate that always passes, or always fails, would go unseen.
func TestTheProofRunsEveryReusableWorkflowGreenAndOnAPlantedDefect(t *testing.T) {
	proof := readReusable(t, "consumer-proof.yml")
	for _, name := range reusableNames(t) {
		clean, planted := 0, 0
		for _, j := range proof.Jobs {
			if j.Uses != "./.github/workflows/"+name {
				continue
			}
			if j.With["expect-failure"] == true {
				planted++
			} else {
				clean++
			}
		}
		if clean == 0 || planted == 0 {
			t.Errorf("consumer-proof.yml calls %s on %d clean and %d planted consumers; it needs at least one of each", name, clean, planted)
		}
	}
}

// Diff mode compares with a base ref (origin/main, a merge base), which a shallow checkout does not
// have: every job of a reusable workflow that runs go-qa with --changed checks out the full history.
func TestEveryJobThatRunsDiffModeChecksOutTheFullHistory(t *testing.T) {
	for _, name := range reusableNames(t) {
		for jobName, j := range readReusable(t, name).Jobs {
			runsDiff := false
			for _, s := range j.Steps {
				runsDiff = runsDiff || strings.Contains(s.Run, "--changed")
			}
			if !runsDiff {
				continue
			}
			checkouts := 0
			for _, s := range j.Steps {
				if !strings.HasPrefix(s.Uses, "actions/checkout@") {
					continue
				}
				checkouts++
				if s.With["fetch-depth"] != 0 {
					t.Errorf("%s job %s runs --changed but its checkout has fetch-depth %v, not 0: diff mode cannot find its base in a shallow clone", name, jobName, s.With["fetch-depth"])
				}
			}
			if checkouts == 0 {
				t.Errorf("%s job %s runs --changed but checks nothing out", name, jobName)
			}
		}
	}
}

// arm64 is part of the estate: every reusable workflow runs on it by default, and a caller leaves it
// out only by setting the arm64 input to false, never by omission. The scope job reads the change
// and builds nothing, so it stays on amd64.
func TestEveryReusableWorkflowRunsOnArm64ByDefault(t *testing.T) {
	for _, name := range reusableNames(t) {
		w := readReusable(t, name)
		in, ok := w.On.WorkflowCall.Inputs["arm64"].(map[string]any)
		if !ok {
			t.Errorf("%s has no arm64 input: a caller could not opt out explicitly", name)
			continue
		}
		if in["type"] != "boolean" || in["default"] != true {
			t.Errorf("%s: the arm64 input must be a boolean defaulting to true, not %v", name, in)
		}
		for jobName, j := range w.Jobs {
			// The release builds once, runs every platform's binaries in its smoke job, and signs
			// from one runner: only the smoke job needs the runner matrix.
			if jobName == "scope" || (name == "reusable-release.yml" && jobName != "smoke") {
				continue
			}
			if j.RunsOn != "${{ matrix.runner }}" {
				t.Errorf("%s job %s runs on %q, not on the runner matrix, so it never runs on arm64", name, jobName, j.RunsOn)
			}
			expr := fmt.Sprint(j.Strategy.Matrix["runner"])
			if jobName == "smoke" {
				expr = fmt.Sprint(j.Strategy.Matrix["include"])
			}
			if !strings.Contains(expr, "inputs.arm64") {
				t.Errorf("%s job %s: the runner matrix %q does not depend on the arm64 input", name, jobName, expr)
			}
			if !strings.Contains(expr, "ubuntu-24.04-arm") && !strings.Contains(expr, "inputs.runners") {
				t.Errorf("%s job %s: the runner matrix %q names no arm64 runner", name, jobName, expr)
			}
		}
	}
	runners, ok := readReusable(t, "reusable-go-qa.yml").On.WorkflowCall.Inputs["runners"].(map[string]any)
	if !ok || !strings.Contains(fmt.Sprint(runners["default"]), "ubuntu-24.04-arm") {
		t.Errorf("reusable-go-qa.yml: the default runners must include ubuntu-24.04-arm, got %v", runners)
	}
}

// A binary nobody ran is not signed: the release signs and publishes only in a job that waits for
// every runner's smoke job, and that job builds nothing, so what it signs is what smoke ran.
func TestTheReleaseSignsOnlyWhatEveryRunnerRan(t *testing.T) {
	w := readReusable(t, "reusable-release.yml")
	needs := func(job string) []string {
		var out []string
		switch v := w.Jobs[job].Needs.(type) {
		case string:
			out = append(out, v)
		case []any:
			for _, n := range v {
				out = append(out, fmt.Sprint(n))
			}
		}
		return out
	}
	for _, dep := range []string{"build", "smoke"} {
		if !slices.Contains(needs("publish"), dep) {
			t.Errorf("publish does not need %s: it could sign before every runner ran its binaries", dep)
		}
	}
	if !slices.Contains(needs("smoke"), "build") {
		t.Error("smoke does not need build: it would run nothing that is shipped")
	}
	for _, s := range w.Jobs["publish"].Steps {
		if strings.Contains(s.Run, "go build") {
			t.Error("publish builds: it would sign binaries other than the ones smoke ran")
		}
	}
	smokeRuns := false
	for _, s := range w.Jobs["smoke"].Steps {
		_, hasArgs := s.Env["SMOKE_ARGS"]
		smokeRuns = smokeRuns || hasArgs
	}
	if !smokeRuns {
		t.Error("smoke never uses smoke-args")
	}
}
