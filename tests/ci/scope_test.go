package ci_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	scopeBegin = "# ci-scope begin"
	scopeEnd   = "# ci-scope end"
)

// scopeJudge and scopeDocs are the workflows' default patterns, read once by the scope test.
var scopeJudge, scopeDocs string

// workflowDefault is the default of an input of a reusable workflow; both workflows must agree.
func workflowDefault(t *testing.T, input string) string {
	t.Helper()
	var value string
	for i, name := range []string{"reusable-go-qa.yml", "reusable-cross-build.yml"} {
		spec, ok := readReusable(t, name).On.WorkflowCall.Inputs[input].(map[string]any)
		if !ok {
			t.Fatalf("%s has no input %s", name, input)
		}
		got, isText := spec["default"].(string)
		if !isText {
			t.Fatalf("%s: the input %s has no text default", name, input)
		}
		if i > 0 && got != value {
			t.Fatalf("the workflows disagree on the default of %s", input)
		}
		value = got
	}
	return value
}

func readRepoFile(t *testing.T, elems ...string) string {
	t.Helper()
	root, err := os.OpenRoot(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := root.ReadFile(filepath.Join(elems...))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// scopeBlock is the lines from the begin marker to the end marker, with the indentation of the
// begin marker removed.
func scopeBlock(t *testing.T, text, where string) string {
	t.Helper()
	var out []string
	indent := -1
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		switch {
		case indent < 0 && trimmed == scopeBegin:
			indent = len(line) - len(trimmed)
			out = append(out, trimmed)
		case indent >= 0:
			if len(line) >= indent && strings.TrimSpace(line[:indent]) == "" {
				out = append(out, line[indent:])
			} else {
				out = append(out, strings.TrimLeft(line, " "))
			}
			if trimmed == scopeEnd {
				return strings.Join(out, "\n")
			}
		}
	}
	t.Fatalf("%s has no %q ... %q block", where, scopeBegin, scopeEnd)
	return ""
}

// The scope decision is one script and two inlined copies; a copy that drifted would decide
// differently from the one the cases below prove.
func TestTheInlinedScopeBlocksAreTheScript(t *testing.T) {
	want := scopeBlock(t, readRepoFile(t, ".github", "scripts", "ci-scope.sh"), "ci-scope.sh")
	for _, name := range []string{"reusable-go-qa.yml", "reusable-cross-build.yml"} {
		if got := scopeBlock(t, readRepoFile(t, ".github", "workflows", name), name); got != want {
			t.Errorf("%s holds a scope block that is not .github/scripts/ci-scope.sh", name)
		}
	}
}

type scopeCase struct {
	name    string
	env     map[string]string
	earlier map[string]string // files changed by an earlier commit of the branch ($MIDDLE is its sha)
	changed map[string]string // files changed on the branch
	want    string            // mode/reason, or "failed" when the script must refuse to decide
	base    string            // expected base, "" when none is reported
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, errOut.String())
	}
	return strings.TrimSpace(out.String())
}

func writeIn(t *testing.T, dir, name, content string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	if parent := filepath.Dir(name); parent != "." {
		if err = root.MkdirAll(parent, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err = root.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readIn(t *testing.T, dir, name string) string {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := root.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	data, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func runScope(t *testing.T, c scopeCase) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	writeIn(t, dir, "main.go", "package main\n")
	writeIn(t, dir, "README.md", "x\n")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	before := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "checkout", "-q", "-b", "work")
	middle := before
	if len(c.earlier) > 0 {
		for name, content := range c.earlier {
			writeIn(t, dir, name, content)
		}
		git(t, dir, "add", "-A")
		git(t, dir, "commit", "-q", "-m", "earlier")
		middle = git(t, dir, "rev-parse", "HEAD")
	}
	for name, content := range c.changed {
		writeIn(t, dir, name, content)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "change")

	outDir := t.TempDir()
	outFile := filepath.Join(outDir, "output")
	script, err := filepath.Abs(filepath.Join("..", "..", ".github", "scripts", "ci-scope.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "bash", script)
	cmd.Dir = dir
	env := []string{
		"PATH=" + os.Getenv("PATH"), "GITHUB_OUTPUT=" + outFile, "DEFAULT_BRANCH=main",
		"JUDGE_PATHS=" + scopeJudge, "DOCS_PATHS=" + scopeDocs, `RELEASE_BRANCH_REGEX=^release([/-].*)?$`, `RELEASE_TITLE_REGEX=^Release v?[0-9]+\.[0-9]+\.[0-9]+`,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
	}
	for k, v := range c.env {
		switch v {
		case "$BEFORE":
			v = before
		case "$MIDDLE":
			v = middle
		}
		env = append(env, k+"="+v)
	}
	cmd.Env = env
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	if err = cmd.Run(); err != nil {
		if c.want == "failed" {
			return "failed", ""
		}
		t.Fatalf("%s: %v: %s", c.name, err, errOut.String())
	}
	data := readIn(t, outDir, "output")
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		k, v, _ := strings.Cut(line, "=")
		fields[k] = v
	}
	return fields["mode"] + "/" + fields["reason"], fields["base"]
}

func TestScopeDecidesHowMuchQAAChangeOwes(t *testing.T) {
	scopeJudge, scopeDocs = workflowDefault(t, "judge-paths"), workflowDefault(t, "docs-paths")
	pr := map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "feature"}
	cases := []scopeCase{
		{name: "manual run", env: map[string]string{"GITHUB_EVENT_NAME": "workflow_dispatch"}, want: "full/manual"},
		{name: "scheduled run", env: map[string]string{"GITHUB_EVENT_NAME": "schedule"}, want: "full/scheduled"},
		{name: "release tag", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/tags/v1.2.3"}, want: "full/release-tag"},
		{
			name: "a branch is not a tag", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/v1-fix", "BEFORE": "$BEFORE"},
			changed: map[string]string{"main.go": "package main\n// x\n"}, want: "diff/diff",
		},
		{name: "release branch pull request", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "release/1.2"}, want: "full/release-pr"},
		{name: "a push to a release branch", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/release/1.2", "BEFORE": "$BEFORE"}, changed: map[string]string{"docs/a.md": "x\n"}, want: "full/release-branch"},
		{name: "a push to a branch that only starts with release", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/releases", "BEFORE": "$BEFORE"}, changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "diff/diff"},
		{name: "release- branch into main", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "release-1.2"}, want: "full/release-pr"},
		{
			name: "a branch that only starts with release", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "releases"},
			changed: map[string]string{"main.go": "package main\n// x\n"}, want: "diff/diff", base: "origin/main",
		},
		{
			name: "a release pull request into a branch other than main", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "bump", "PR_TITLE": "Release 1.4.0"},
			want: "full/release-pr",
		},
		{
			name: "a title that only mentions a release", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "fix", "PR_TITLE": "Fix the Release workflow"},
			changed: map[string]string{"main.go": "package main\n// x\n"}, want: "diff/diff", base: "origin/main",
		},
		{
			name: "a push to the default branch is not a full run", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main", "BEFORE": "$BEFORE"},
			changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "diff/diff",
		},
		{
			name: "a push whose before is not in the clone", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main", "BEFORE": strings.Repeat("a", 40)},
			changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "full/no-base",
		},
		{name: "code under docs is code", env: pr, changed: map[string]string{"docs/examples/x.go": "package x\n"}, want: "diff/diff", base: "origin/main"},
		{name: "code under a changelog-like name is code", env: pr, changed: map[string]string{"CHANGELOG-gen/main.go": "package main\n"}, want: "diff/diff", base: "origin/main"},
		{name: "a licence is documentation", env: pr, changed: map[string]string{"LICENSE": "x\n", "docs/a/b.md": "y\n"}, want: "docs-only/docs-only", base: "origin/main"},
		{name: "a nested module's qa configuration changes", env: pr, changed: map[string]string{"sub/qa/go-qa.toml": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "a nested module's tool lock changes", env: pr, changed: map[string]string{"sub/tools.lock": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{
			name: "pathspec magic in a pattern is refused", env: map[string]string{"GITHUB_EVENT_NAME": "pull_request", "BASE_REF": "main", "HEAD_REF": "f", "DOCS_PATHS": ":(glob)docs/**"},
			changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "failed",
		},
		{
			name:    "a docs push cannot carry an earlier code commit of the branch through",
			env:     map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/work", "BEFORE": "$MIDDLE"},
			earlier: map[string]string{"pkg/a.go": "package pkg\n"}, changed: map[string]string{"docs/a.md": "x\n"}, want: "diff/diff", base: "origin/main",
		},
		{
			name:    "on the default branch a push is measured against what it was",
			env:     map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main", "BEFORE": "$MIDDLE"},
			earlier: map[string]string{"pkg/a.go": "package pkg\n"}, changed: map[string]string{"docs/a.md": "x\n"}, want: "docs-only/docs-only",
		},
		{name: "docs only", env: pr, changed: map[string]string{"README.md": "y\n", "docs/guide/a.md": "z\n"}, want: "docs-only/docs-only", base: "origin/main"},
		{name: "no change at all", env: pr, want: "docs-only/no-change", base: "origin/main"},
		{name: "one go file", env: pr, changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "diff/diff", base: "origin/main"},
		{name: "docs and code", env: pr, changed: map[string]string{"README.md": "y\n", "pkg/a.go": "package pkg\n"}, want: "diff/diff", base: "origin/main"},
		{name: "a workflow changes", env: pr, changed: map[string]string{".github/workflows/ci.yml": "name: x\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "go.mod changes", env: pr, changed: map[string]string{"go.mod": "module m\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "a nested go.sum changes", env: pr, changed: map[string]string{"src/go.sum": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "the go-qa configuration changes", env: pr, changed: map[string]string{"qa/go-qa.toml": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "the lint configuration changes", env: pr, changed: map[string]string{".golangci.yml": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{name: "a pinned tool changes", env: pr, changed: map[string]string{"tools.lock": "x\n"}, want: "full/judge-change", base: "origin/main"},
		{
			name: "a push is measured against what the branch was", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/work", "BEFORE": "$BEFORE"},
			changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "diff/diff",
		},
		{
			name: "a new branch is measured against the default branch", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/work", "BEFORE": strings.Repeat("0", 40)},
			changed: map[string]string{"pkg/a.go": "package pkg\n"}, want: "diff/diff", base: "origin/main",
		},
		{
			name: "a docs push", env: map[string]string{"GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/work", "BEFORE": "$BEFORE"},
			changed: map[string]string{"docs/a.md": "x\n"}, want: "docs-only/docs-only",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, base := runScope(t, c)
			if got != c.want {
				t.Errorf("mode/reason %s, want %s", got, c.want)
			}
			if c.base != "" && base != c.base {
				t.Errorf("base %q, want %q", base, c.base)
			}
		})
	}
}
