package ci_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/builtin"
	"github.com/LongTermSupport/go-qa-ci/internal/ci"
)

const setupGo = "jobs:\n  go:\n    steps:\n      - uses: actions/checkout@v4\n      - uses: actions/setup-go@v5\n        with:\n          go-version-file: sub/go.mod\n"

// repo writes files into a temporary project root.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// The defect: a module in sub/ with setup-go left at its default key, go.sum at the root being absent.
func TestSetupGoCacheKeyedOnAMissingGoSumIsReported(t *testing.T) {
	root := repo(t, map[string]string{"sub/go.mod": "module m\n", "sub/go.sum": "", ".github/workflows/ci.yml": setupGo})
	got, err := ci.Scan(root, ci.Options{Modules: []string{"sub"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %v", got)
	}
	f := got[0]
	if f.Rule != builtin.CISetupGoCache || f.Path != ".github/workflows/ci.yml" || f.Line != 5 || !strings.Contains(f.Message, `"go.sum"`) || !strings.Contains(f.Message, "sub/go.sum") {
		t.Errorf("got %+v", f)
	}
}

func TestSetupGoCacheKeyNamingNoFileIsReported(t *testing.T) {
	root := repo(t, map[string]string{"sub/go.sum": "", ".github/workflows/ci.yml": setupGo + "          cache-dependency-path: missing/go.sum\n"})
	got, err := ci.Scan(root, ci.Options{})
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Message, `"missing/go.sum"`) {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestSetupGoCacheThatCanRestoreIsNotReported(t *testing.T) {
	cases := map[string]string{
		"a go.sum named":                setupGo + "          cache-dependency-path: sub/go.sum\n",
		"a block with a glob":           setupGo + "          cache-dependency-path: |\n            sub/go.sum\n            */go.sum\n",
		"a recursive glob":              setupGo + "          cache-dependency-path: \"**/go.sum\"\n",
		"a ./ prefix":                   setupGo + "          cache-dependency-path: ./sub/go.sum\n",
		"the cache off":                 setupGo + "          cache: false\n",
		"the cache off string":          setupGo + "          cache: \"false\"\n",
		"an expression":                 setupGo + "          cache-dependency-path: ${{ matrix.sum }}\n",
		"a version that does not cache": strings.Replace(setupGo, "setup-go@v5", "setup-go@v3", 1),
		"a cache expression":            setupGo + "          cache: ${{ matrix.cache }}\n",
		"a directory pattern":           setupGo + "          cache-dependency-path: sub\n",
		"a comment line":                setupGo + "          cache-dependency-path: |\n            # keyed here\n            sub/go.sum\n",
		"another action":                "jobs:\n  go:\n    steps:\n      - uses: actions/cache@v4\n        with:\n          path: x\n",
	}
	for name, workflow := range cases {
		t.Run(name, func(t *testing.T) {
			root := repo(t, map[string]string{"sub/go.sum": "", ".github/workflows/ci.yml": workflow})
			if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 0 {
				t.Errorf("got %v, %v", got, err)
			}
		})
	}
}

func TestDefaultKeyIsFineWhenGoSumIsAtTheRoot(t *testing.T) {
	root := repo(t, map[string]string{"go.sum": "", ".github/workflows/ci.yml": setupGo})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 0 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestOnlyANegatedPatternLeavesNothingToKeyOn(t *testing.T) {
	root := repo(t, map[string]string{"sub/go.sum": "", ".github/workflows/ci.yml": setupGo + "          cache-dependency-path: \"!sub/go.sum\"\n"})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestScanReadsEveryWorkflowAndNoneIsFine(t *testing.T) {
	if got, err := ci.Scan(t.TempDir(), ci.Options{}); err != nil || len(got) != 0 {
		t.Errorf("no workflows: %v, %v", got, err)
	}
	root := repo(t, map[string]string{".github/workflows/a.yml": setupGo, ".github/workflows/b.yaml": setupGo, ".github/workflows/notes.md": "x"})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 2 {
		t.Errorf("two workflows: %v, %v", got, err)
	}
}

func TestScanFailsOnAWorkflowItCannotParse(t *testing.T) {
	root := repo(t, map[string]string{".github/workflows/bad.yml": "jobs: [unclosed\n"})
	if _, err := ci.Scan(root, ci.Options{}); err == nil || !strings.Contains(err.Error(), "bad.yml") {
		t.Errorf("got %v", err)
	}
}

func TestAnOldSetupGoThatIsAskedToCacheIsJudged(t *testing.T) {
	old := strings.Replace(setupGo, "setup-go@v5", "setup-go@v3", 1) + "          cache: true\n"
	root := repo(t, map[string]string{"sub/go.sum": "", ".github/workflows/ci.yml": old})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestAnEmptyKeyFallsBackToTheDefault(t *testing.T) {
	root := repo(t, map[string]string{"sub/go.sum": "", ".github/workflows/ci.yml": setupGo + "          cache-dependency-path: \"\"\n"})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}

func TestAGoSumUnderNodeModulesIsNotAKey(t *testing.T) {
	root := repo(t, map[string]string{"node_modules/x/go.sum": "", ".github/workflows/ci.yml": setupGo + "          cache-dependency-path: \"**/go.sum\"\n"})
	if got, err := ci.Scan(root, ci.Options{}); err != nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
}
