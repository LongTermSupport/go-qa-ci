package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
)

// A module named through a link is one the scans do not read, whichever setting names it.
func TestAModuleNamedThroughALinkIsRefused(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"modules":            "modules = [\"linked\"]\n",
		"a part of the path": "modules = [\"through/real\"]\n",
		"analyzers.module":   "[analyzers]\nmodule = \"linked\"\ndriver = \"./driver\"\n",
		"analyzers.driver":   "[analyzers]\ndriver = \"./linked\"\n",
		"driver in a module": "[analyzers]\nmodule = \"real\"\ndriver = \"./driver\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			for file, content := range map[string]string{"real/go.mod": "module example.com/real\n", "qa/go-qa.toml": text} {
				path := filepath.Join(root, file)
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			links := map[string]string{"linked": "real", "through": "."}
			if name == "driver in a module" {
				links["real/driver"] = "."
			}
			for link, target := range links {
				if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
					t.Fatal(err)
				}
			}
			got, err := config.Load(root, "")
			if err == nil {
				t.Fatalf("loaded: modules %v, analyzers.module %q", got.Modules, got.Analyzers.Module)
			}
			// The linked module is the one thing wrong here: the driver inside it is no link.
			if name == "analyzers.module" && (!strings.Contains(err.Error(), "analyzers.module \"linked\" is or passes") || strings.Contains(err.Error(), "analyzers.driver")) {
				t.Errorf("got %v", err)
			}
		})
	}
}
