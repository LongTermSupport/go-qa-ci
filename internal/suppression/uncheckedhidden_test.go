package suppression_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const depMod = "module example.com/dep\n\ngo 1.26\n"

const needsDep = fixtureMod + "\nrequire example.com/dep v0.0.0\n"

// ./... leaves out a dot-directory and what is below a vendor directory, as it does testdata. A
// replace directive or a link compiles such code under a path that does not name it.
func TestScanFollowsIntoAHiddenOrVendoredDirectory(t *testing.T) {
	for name, held := range map[string]string{
		"a dot-directory":          ".hidden/dep",
		"below a vendor directory": "third/vendor/dep",
	} {
		t.Run("replace into "+name, func(t *testing.T) {
			dir := goProject(t, map[string]string{
				"go.mod":         needsDep + "\nreplace example.com/dep => ./" + held + "\n",
				"main.go":        importing("example.com/dep"),
				held + "/go.mod": depMod,
				held + "/dep.go": heldSource,
			})
			build(t, dir)
			want := []string{"go::unchecked-import@main.go:3"}
			if got := reported(t, dir); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
		t.Run("link into "+name, func(t *testing.T) {
			dir := goProject(t, map[string]string{
				"go.mod":          fixtureMod,
				"main.go":         importing("example.com/fixture/shown"),
				held + "/held.go": heldSource,
			})
			symlink(t, dir, filepath.FromSlash(held), "shown")
			build(t, dir)
			want := []string{"go::unchecked-import@main.go:3"}
			if got := reported(t, dir); !slices.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// ./... takes a package whose own directory is named vendor, and no gate of this project reads a
// directory outside it whatever its name.
func TestScanPassesOverWhatIsNotHiddenInTheProject(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a package named vendor": {
			"project/go.mod":                    fixtureMod,
			"project/main.go":                   importing("example.com/fixture/internal/vendor"),
			"project/internal/vendor/vendor.go": heldSource,
		},
		"a dot-directory outside the project": {
			"project/go.mod":    needsDep + "\nreplace example.com/dep => ../.cache/dep\n",
			"project/main.go":   importing("example.com/dep"),
			".cache/dep/go.mod": depMod,
			".cache/dep/dep.go": heldSource,
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(goProject(t, files), "project")
			build(t, dir)
			if got := reported(t, dir); len(got) != 0 {
				t.Errorf("got %v, want nothing", got)
			}
		})
	}
}

// A go.work use entry may name a module outside the project, and go applies that module's replace
// directives to the whole build.
func TestScanReadsTheReplacesOfAUseModuleOutsideTheProject(t *testing.T) {
	dir := filepath.Join(goProject(t, map[string]string{
		"project/go.mod":              needsDep,
		"project/go.work":             "go 1.26\n\nuse (\n\t.\n\t../shared\n)\n",
		"project/main.go":             importing("example.com/dep"),
		"project/testdata/dep/go.mod": depMod,
		"project/testdata/dep/dep.go": heldSource,
		"shared/go.mod": "module example.com/shared\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\n" +
			"replace example.com/dep => ../project/testdata/dep\n",
	}), "project")
	build(t, dir)
	want := []string{"go::unchecked-import@main.go:3"}
	if got := reported(t, dir); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// A use entry written as an absolute path is the same module as its go.mod in the project.
func TestScanKnowsAUseModuleWrittenAsAnAbsolutePath(t *testing.T) {
	requireDep := "\ngo 1.26\n\nrequire example.com/dep v0.0.0\n"
	dir := goProject(t, map[string]string{
		"go.mod":              fixtureMod,
		"a/go.mod":            "module example.com/a\n" + requireDep + "\nreplace example.com/dep => ../testdata/dep\n",
		"b/go.mod":            "module example.com/b\n" + requireDep,
		"b/main.go":           importing("example.com/dep"),
		"testdata/dep/go.mod": depMod,
		"testdata/dep/dep.go": heldSource,
	})
	work := "go 1.26\n\nuse (\n\t.\n\t" + filepath.ToSlash(filepath.Join(dir, "a")) + "\n\t./b\n)\n"
	if err := os.WriteFile(filepath.Join(dir, "go.work"), []byte(work), 0o600); err != nil {
		t.Fatal(err)
	}
	build(t, dir)
	want := []string{"go::unchecked-import@b/main.go:3"}
	if got := reported(t, dir); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
