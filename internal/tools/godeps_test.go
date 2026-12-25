package tools_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/pipeline"
	"github.com/LongTermSupport/go-qa-ci/internal/tools"
)

const depsGoMod = "module example.com/app\n\ngo 1.26\n\nrequire example.com/lib v1.0.0\n"

func depsProject(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, text := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func runGoDeps(t *testing.T, root string, cfg config.Config) (pipeline.Outcome, string) {
	t.Helper()
	var stderr bytes.Buffer
	outcome := tools.Executor{Ctx: tools.Context{Root: root, Config: cfg}, Stderr: &stderr}.Run(pipeline.Step{Name: "go-deps"})
	return outcome, stderr.String()
}

func TestGoDepsIsAToolOfTheDetectorsPhaseAndOffByDefault(t *testing.T) {
	t.Parallel()
	tool, found := tools.FromName("go-deps")
	if !found || tool.Phase != pipeline.PhaseDetectors {
		t.Fatalf("go-deps: found=%v phase=%v", found, tool.Phase)
	}
	if tool.Enabled(config.Default().Tools) {
		t.Fatal("go-deps must be opt-in: a gate that fails every repository without an allowlist cannot be on by default")
	}
}

func TestGoDepsPassesWhenTheAllowlistMatches(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{"go.mod": depsGoMod, "go-deps.allowlist": "module\texample.com/lib\tParses things.\n"})
	outcome, stderr := runGoDeps(t, root, config.Default())
	if outcome.Kind != pipeline.KindPassed || stderr != "" {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestGoDepsFailsOnAnUnlistedModuleNamingTheRuleAndGoMod(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{"go.mod": depsGoMod, "go-deps.allowlist": "# nothing\n"})
	outcome, stderr := runGoDeps(t, root, config.Default())
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.GoDepsUnlisted+"]") || !strings.Contains(stderr, "--> go.mod") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestGoDepsLocatesAStaleRowInTheAllowlist(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{"go.mod": depsGoMod, "go-deps.allowlist": "module\texample.com/lib\ta\nmodule\texample.com/gone\tb\n"})
	outcome, stderr := runGoDeps(t, root, config.Default())
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.GoDepsStale+"]") || !strings.Contains(stderr, "--> go-deps.allowlist:2") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestGoDepsFailsWhenTheAllowlistIsMissing(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{"go.mod": depsGoMod})
	outcome, stderr := runGoDeps(t, root, config.Default())
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.GoDepsInvalid+"]") || !strings.Contains(stderr, "go-deps.allowlist") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestGoDepsFailsOnAnAllowlistItCannotParse(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{"go.mod": depsGoMod, "go-deps.allowlist": "bogus\tx\ty\n"})
	outcome, stderr := runGoDeps(t, root, config.Default())
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "error["+builtin.GoDepsInvalid+"]") || !strings.Contains(stderr, "line 1") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}

func TestGoDepsReadsTheAllowlistNamedInTheConfigurationBesideEachModule(t *testing.T) {
	t.Parallel()
	root := depsProject(t, map[string]string{
		"go.mod":                  depsGoMod,
		"deps/allowed":            "module\texample.com/lib\ta\n",
		"nested/go.mod":           "module example.com/nested\n\ngo 1.26\n\nrequire example.com/other v1.0.0\n",
		"nested/deps/allowed":     "# nothing\n",
		"nested/nested.go":        "package nested\n",
		"nested/internal/doc.txt": "x\n",
	})
	cfg := config.Default()
	cfg.GoDeps.Allowlist = "deps/allowed"
	cfg.Modules = []string{"nested"}
	outcome, stderr := runGoDeps(t, root, cfg)
	if outcome.Kind != pipeline.KindFailed || !strings.Contains(stderr, "--> nested/go.mod") || strings.Contains(stderr, "--> go.mod\n") {
		t.Fatalf("outcome %+v, stderr %q", outcome, stderr)
	}
}
