package ci_test

import (
	"encoding/json"
	"os/exec"
	"testing"
)

// probeModule is a public dependency of this module, read the way a consumer's tool directive
// release would be.
const probeModule = "go.yaml.in/yaml/v3"

// TestProbeModuleCacheKnowsTheReleaseCommit prints, by failing on purpose, whether the module
// cache names the commit a release was built from.
func TestProbeModuleCacheKnowsTheReleaseCommit(t *testing.T) {
	out, err := exec.CommandContext(t.Context(), "go", "list", "-m", "-json", probeModule).Output()
	if err != nil {
		t.Fatalf("probe: go list failed for %s: %v", probeModule, err)
	}
	var info struct {
		Version string
		Origin  *struct{ Hash string }
	}
	if err = json.Unmarshal(out, &info); err != nil {
		t.Fatalf("probe: go list output for %s is not JSON: %v", probeModule, err)
	}
	known := "no"
	if info.Origin != nil && len(info.Origin.Hash) == 40 {
		known = "yes"
	}
	t.Fatalf("probe: module %s %s: the cache names the release commit: %s", probeModule, info.Version, known)
}
