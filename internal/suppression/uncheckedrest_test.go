package suppression_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

func goProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func reported(t *testing.T, dir string) []string {
	t.Helper()
	result, err := suppression.Scan(dir, suppression.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range result.Suppressions {
		got = append(got, s.String())
	}
	return got
}

// build compiles the project, to prove that go takes what a row says it takes.
func build(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "go", "build", "./...")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
}

const (
	fixtureMod = "module example.com/fixture\n\ngo 1.26\n"
	heldSource = "package held\n\nfunc Name() string { return \"held\" }\n"
)

func importing(path string) string {
	return "package main\n\nimport held \"" + path + "\"\n\nfunc main() { println(held.Name()) }\n"
}

// A replace directive or a go.work entry compiles a left-out directory under a path that does
// not name it.
func TestScanFollowsAModuleIntoALeftOutDirectory(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"replace": {
			"go.mod": fixtureMod + "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ./testdata/dep\n",
		},
		"go.work use": {
			"go.mod":  fixtureMod,
			"go.work": "go 1.26\n\nuse (\n\t.\n\t./testdata/dep\n)\n",
		},
		"go.work replace": {
			"go.mod":  fixtureMod + "\nrequire example.com/dep v0.0.0\n",
			"go.work": "go 1.26\n\nuse .\n\nreplace example.com/dep => ./testdata/dep\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			files["main.go"] = importing("example.com/dep")
			files["testdata/dep/go.mod"] = "module example.com/dep\n\ngo 1.26\n"
			files["testdata/dep/dep.go"] = heldSource
			dir := goProject(t, files)
			build(t, dir)
			want := []string{"go::unchecked-import@main.go:3"}
			if got := reported(t, dir); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// A symbolic link to a left-out directory is an ordinary name that an import can use.
func TestScanFollowsALinkedPackageIntoALeftOutDirectory(t *testing.T) {
	dir := goProject(t, map[string]string{
		"go.mod":                fixtureMod,
		"main.go":               importing("example.com/fixture/shown"),
		"testdata/real/real.go": heldSource,
	})
	symlink(t, dir, filepath.Join("testdata", "real"), "shown")
	build(t, dir)
	want := []string{"go::unchecked-import@main.go:3"}
	if got := reported(t, dir); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// ./... leaves out what is below a vendor directory, at any depth.
func TestScanReportsAnImportBelowANestedVendor(t *testing.T) {
	dir := goProject(t, map[string]string{
		"go.mod":                fixtureMod,
		"main.go":               importing("example.com/fixture/pkg/vendor/held"),
		"pkg/vendor/held/in.go": heldSource,
		"pkg/shown/shown.go":    "package shown\n",
	})
	build(t, dir)
	want := []string{"go::unchecked-import@main.go:3"}
	if got := reported(t, dir); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// go compiles no file whose name starts with "_" or ".", so its imports take nothing in.
func TestScanPassesOverTheImportsOfAFileGoIgnores(t *testing.T) {
	dir := goProject(t, map[string]string{
		"go.mod":  fixtureMod,
		"_old.go": importing("example.com/fixture/_held"),
		".new.go": importing("example.com/fixture/testdata/held"),
	})
	if got := reported(t, dir); len(got) != 0 {
		t.Errorf("got %v, want nothing", got)
	}
}
