package runners_test

import (
	"bytes"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/runners"
	"github.com/LongTermSupport/go-qa-ci/internal/tooltest"
)

// advisory is an entry of a local vulnerability database that declares a standard library function
// vulnerable, so the real govulncheck can be asked what it reaches without the network.
func advisory(id, pkg, symbol string) string {
	return `{"schema_version":"1.3.1","id":"` + id + `","modified":"2000-01-01T00:00:00Z",` +
		`"published":"2000-01-01T00:00:00Z","summary":"` + symbol + `","details":"` + symbol + `",` +
		`"affected":[{"package":{"name":"stdlib","ecosystem":"Go"},` +
		`"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}],` +
		`"ecosystem_specific":{"imports":[{"path":"` + pkg + `","symbols":["` + symbol + `"]}]}}]}`
}

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		at := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The vulnerable calls are made from tests alone: one from the external test package, and two from
// a test in the package it tests, one of them into a package that nothing else imports. The second
// row is the upstream report's shape (golang/go#80601): no external test.
func TestGovulncheckReachesTheCallsOfTests(t *testing.T) {
	_, lookErr := exec.LookPath("govulncheck")
	tooltest.Require(t, "govulncheck", lookErr)
	const external, inPackage, alone = "GO-2000-0001", "GO-2000-0002", "GO-2000-0003"
	database := writeFiles(t, map[string]string{
		"index/db.json": `{"modified":"2000-01-01T00:00:00Z"}`,
		"index/modules.json": `[{"path":"stdlib","vulns":[` +
			`{"id":"` + external + `","modified":"2000-01-01T00:00:00Z"},` +
			`{"id":"` + inPackage + `","modified":"2000-01-01T00:00:00Z"},` +
			`{"id":"` + alone + `","modified":"2000-01-01T00:00:00Z"}]}]`,
		"ID/" + external + ".json":  advisory(external, "strings", "ToUpper"),
		"ID/" + inPackage + ".json": advisory(inPackage, "strings", "ToLower"),
		"ID/" + alone + ".json":     advisory(alone, "encoding/ascii85", "MaxEncodedLen"),
	})
	sources := map[string]string{
		"go.mod":  "module example.com/fixture\n\ngo 1.26\n",
		"held.go": "package held\n\nfunc Name() string { return \"held\" }\n",
		"external_test.go": "package held_test\n\nimport (\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
			"func TestExternal(t *testing.T) { t.Log(strings.ToUpper(\"a\")) }\n",
		"internal_test.go": "package held\n\nimport (\n\t\"encoding/ascii85\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
			"func TestInPackage(t *testing.T) { t.Log(strings.ToLower(Name()), ascii85.MaxEncodedLen(1)) }\n",
	}
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(database)}
	t.Run("beside an external test", func(t *testing.T) {
		wantReached(t, location.String(), writeFiles(t, sources), external, inPackage, alone)
	})
	delete(sources, "external_test.go")
	t.Run("in-package tests alone", func(t *testing.T) {
		wantReached(t, location.String(), writeFiles(t, sources), inPackage, alone)
	})
}

// wantReached runs govulncheck over the module and holds it to the advisories it should reach.
func wantReached(t *testing.T, database, module string, want ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "govulncheck", "-db", database, "-format", "json", "-test", "./...")
	cmd.Dir = module
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("govulncheck: %v\n%s", err, stderr.String())
	}
	found, err := runners.ParseVuln(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range found {
		got = append(got, f.Rule)
	}
	slices.Sort(got)
	if got = slices.Compact(got); !slices.Equal(got, want) {
		t.Errorf("reached %v, want %v", got, want)
	}
}
