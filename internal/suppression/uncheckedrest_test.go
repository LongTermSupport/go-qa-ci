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

// go applies the replace directives of the root module, and of a go.work module, to the whole
// build: another local module's imports are read through them too.
func TestScanAppliesAMainModulesReplaceToTheWholeBuild(t *testing.T) {
	depMod := "module example.com/dep\n\ngo 1.26\n"
	requireDep := "\ngo 1.26\n\nrequire example.com/dep v0.0.0\n"
	for name, row := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"the root's": {
			files: map[string]string{
				"go.mod": fixtureMod + "\nrequire (\n\texample.com/dep v0.0.0\n\texample.com/tools v0.0.0\n)\n\n" +
					"replace example.com/dep => ./testdata/dep\n\nreplace example.com/tools => ./tools\n",
				"main.go":             importing("example.com/tools/pkg"),
				"tools/go.mod":        "module example.com/tools\n" + requireDep,
				"tools/pkg/pkg.go":    "package pkg\n\nimport held \"example.com/dep\"\n\nfunc Name() string { return held.Name() }\n",
				"testdata/dep/go.mod": depMod,
				"testdata/dep/dep.go": heldSource,
			},
			want: []string{"go::unchecked-import@tools/pkg/pkg.go:3"},
		},
		"a go.work module's": {
			files: map[string]string{
				"go.mod":              fixtureMod,
				"go.work":             "go 1.26\n\nuse (\n\t.\n\t./a\n\t./b\n)\n",
				"a/go.mod":            "module example.com/a\n" + requireDep + "\nreplace example.com/dep => ../testdata/dep\n",
				"b/go.mod":            "module example.com/b\n" + requireDep,
				"b/main.go":           importing("example.com/dep"),
				"testdata/dep/go.mod": depMod,
				"testdata/dep/dep.go": heldSource,
			},
			want: []string{"go::unchecked-import@b/main.go:3"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := goProject(t, row.files)
			build(t, dir)
			if got := reported(t, dir); !slices.Equal(got, row.want) {
				t.Errorf("got %v, want %v", got, row.want)
			}
		})
	}
}

// A replace directive of a module that is neither holds for that module's imports alone.
func TestScanAppliesAReplaceToItsOwnModule(t *testing.T) {
	toolsMod := "module example.com/tools\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\n"
	for name, row := range map[string]struct {
		files map[string]string
		want  []string
	}{
		"another module's": {
			files: map[string]string{
				"go.mod":              fixtureMod,
				"main.go":             importing("example.com/fixture/lib"),
				"lib/lib.go":          heldSource,
				"tools/go.mod":        "module example.com/tools\n\ngo 1.26\n\nreplace example.com/fixture/lib => ../testdata/other\n",
				"testdata/other/o.go": heldSource,
			},
		},
		"its own": {
			files: map[string]string{
				"go.mod":                    fixtureMod,
				"tools/go.mod":              toolsMod + "replace example.com/dep => ./testdata/dep\n",
				"tools/main.go":             importing("example.com/dep"),
				"tools/testdata/dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
				"tools/testdata/dep/dep.go": heldSource,
			},
			want: []string{"go::unchecked-import@tools/main.go:3"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := reported(t, goProject(t, row.files)); !slices.Equal(got, row.want) {
				t.Errorf("got %v, want %v", got, row.want)
			}
		})
	}
}

// A module file below the root that does not parse is a template or a scaffold: go never loads
// it, and it fails no run. go itself fails on one it does load.
func TestScanPassesOverAModuleFileThatDoesNotParse(t *testing.T) {
	dir := goProject(t, map[string]string{
		"go.mod":            fixtureMod,
		"templates/go.mod":  "module {{.Name}}\n",
		"_scaffold/go.work": "use ( {{.Dirs}}\n",
	})
	result, err := suppression.Scan(dir, suppression.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Unparseable) != 0 {
		t.Errorf("got %v, want nothing", result.Unparseable)
	}
}

// The name an import uses counts as well as where a link leads.
func TestScanJudgesTheImportedNameOfALink(t *testing.T) {
	outside := goProject(t, map[string]string{"held.go": heldSource})
	dir := goProject(t, map[string]string{
		"go.mod":  fixtureMod,
		"main.go": importing("example.com/fixture/_held"),
	})
	symlink(t, dir, outside, "_held")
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
