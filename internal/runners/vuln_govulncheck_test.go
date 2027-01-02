package runners_test

import (
	"archive/zip"
	"bytes"
	"maps"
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
	location := fileURL(database)
	t.Run("beside an external test", func(t *testing.T) {
		wantReached(t, location, writeFiles(t, sources), external, inPackage, alone)
	})
	delete(sources, "external_test.go")
	t.Run("in-package tests alone", func(t *testing.T) {
		wantReached(t, location, writeFiles(t, sources), inPackage, alone)
	})
}

// The upstream report's shape in full (golang/go#80601): the vulnerable package is of a required
// module, and only a test in the package it tests imports it. govulncheck does not reach it; the
// row holds that gap, which docs/runners.md states, so an upstream fix turns it red. The control
// imports the module from an external test too, and shows the database and the module are read.
// The module is served from a directory, so nothing is fetched.
func TestGovulncheckMissesAModuleOnlyAnInPackageTestImports(t *testing.T) {
	_, lookErr := exec.LookPath("govulncheck")
	tooltest.Require(t, "govulncheck", lookErr)
	const id = "GO-2000-0004"
	const manifest = "module example.com/dep\n\ngo 1.26\n"
	archive := moduleZip(t, "example.com/dep@v1.0.0", map[string]string{"go.mod": manifest, "dep.go": "package dep\n\nfunc Do() {}\n"})
	proxy := writeFiles(t, map[string]string{
		"example.com/dep/@v/list":        "v1.0.0\n",
		"example.com/dep/@v/v1.0.0.info": `{"Version":"v1.0.0","Time":"2000-01-01T00:00:00Z"}`,
		"example.com/dep/@v/v1.0.0.mod":  manifest,
		"example.com/dep/@v/v1.0.0.zip":  archive,
	})
	database := writeFiles(t, map[string]string{
		"index/db.json":      `{"modified":"2000-01-01T00:00:00Z"}`,
		"index/modules.json": `[{"path":"example.com/dep","vulns":[{"id":"` + id + `","modified":"2000-01-01T00:00:00Z"}]}]`,
		"ID/" + id + ".json": `{"schema_version":"1.3.1","id":"` + id + `","modified":"2000-01-01T00:00:00Z",` +
			`"published":"2000-01-01T00:00:00Z","summary":"Do","details":"Do",` +
			`"affected":[{"package":{"name":"example.com/dep","ecosystem":"Go"},` +
			`"ranges":[{"type":"SEMVER","events":[{"introduced":"0"}]}],` +
			`"ecosystem_specific":{"imports":[{"path":"example.com/dep","symbols":["Do"]}]}}]}`,
	})
	for name, value := range map[string]string{
		"GOPROXY": fileURL(proxy), "GOSUMDB": "off", "GOPRIVATE": "", "GONOPROXY": "", "GOWORK": "off",
		"GOTOOLCHAIN": "local", "GOMODCACHE": t.TempDir(), "GOFLAGS": "-mod=mod -modcacherw",
	} {
		t.Setenv(name, value)
	}
	fixture := writeFiles(t, map[string]string{
		"go.mod":           "module example.com/fixture\n\ngo 1.26\n\nrequire example.com/dep v1.0.0\n",
		"held.go":          "package held\n",
		"internal_test.go": "package held\n\nimport (\n\t\"testing\"\n\n\t\"example.com/dep\"\n)\n\nfunc TestInPackage(*testing.T) { dep.Do() }\n",
	})
	t.Run("imported by an in-package test alone", func(t *testing.T) {
		wantReached(t, fileURL(database), fixture)
	})
	external := "package held_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/dep\"\n)\n\nfunc TestExternal(*testing.T) { dep.Do() }\n"
	if err := os.WriteFile(filepath.Join(fixture, "external_test.go"), []byte(external), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("imported by an external test too", func(t *testing.T) {
		wantReached(t, fileURL(database), fixture, id)
	})
}

// moduleZip is a module as a proxy serves it: every file under the module's path and version.
func moduleZip(t *testing.T, prefix string, files map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file, err := archive.Create(prefix + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := file.Write([]byte(files[name])); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func fileURL(dir string) string {
	location := url.URL{Scheme: "file", Path: filepath.ToSlash(dir)}
	return location.String()
}

// wantReached runs govulncheck over the module and holds it to the advisories it should reach.
func wantReached(t *testing.T, database, dir string, want ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "govulncheck", "-db", database, "-format", "json", "-test", "./...")
	cmd.Dir = dir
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
