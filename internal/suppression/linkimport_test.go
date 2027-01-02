package suppression_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/LongTermSupport/go-qa-ci/internal/suppression"
)

func unread(t *testing.T, dir string, opts suppression.Options) []string {
	t.Helper()
	result, err := suppression.Scan(dir, opts)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, file := range result.Unparseable {
		if file.Unread {
			paths = append(paths, file.Path)
		}
	}
	return paths
}

// go reads an imported package through a symbolic link of a directory, or a link among its files
// where the walk does not go, and quotes what it cannot accept. Such an import is reported.
func TestScanReportsAnImportReadThroughALink(t *testing.T) {
	const imported = "example.com/fixture/shown"
	outside := goProject(t, map[string]string{"held.go": heldSource})
	testImport := "package main\n\nimport _ \"" + imported + "\"\n"
	for name, row := range map[string]struct {
		files map[string]string
		// link is the symbolic link's name, and target what it leads to.
		link, target string
		opts         suppression.Options
		at           string
	}{
		"a directory link into an ignored directory": {
			files: map[string]string{"main.go": importing(imported), "local/real/real.go": heldSource},
			link:  "shown", target: filepath.Join("local", "real"),
			opts: suppression.Options{Ignored: []string{"local/"}}, at: "main.go",
		},
		"a directory link out of the project": {
			files: map[string]string{"main.go": importing(imported)},
			link:  "shown", target: outside, at: "main.go",
		},
		"a directory link into .git": {
			files: map[string]string{"main.go": importing(imported), ".git/held/held.go": heldSource},
			link:  "shown", target: filepath.Join(".git", "held"), at: "main.go",
		},
		"imported by a test alone": {
			files: map[string]string{"main_test.go": testImport, "local/real/real.go": heldSource},
			link:  "shown", target: filepath.Join("local", "real"),
			opts: suppression.Options{Ignored: []string{"local/"}}, at: "main_test.go",
		},
		"a file link under testdata": {
			files: map[string]string{"main.go": importing("example.com/fixture/testdata/held"), "local/real.go": heldSource, "testdata/held/other.go": heldSource},
			link:  "testdata/held/real.go", target: filepath.Join("..", "..", "local", "real.go"),
			opts: suppression.Options{Ignored: []string{"local/"}}, at: "main.go",
		},
		"a file link under scan_exclude": {
			files: map[string]string{"main.go": importing("example.com/fixture/gen"), "local/real.go": heldSource, "gen/other.go": heldSource},
			link:  "gen/real.go", target: filepath.Join("..", "local", "real.go"),
			opts: suppression.Options{Ignored: []string{"local/"}, Exclude: []string{"gen"}}, at: "main.go",
		},
		"a file link under vendor": {
			files: map[string]string{"main.go": importing("example.com/dep"), "local/real.go": heldSource, "vendor/example.com/dep/other.go": heldSource},
			link:  "vendor/example.com/dep/real.go", target: filepath.Join("..", "..", "..", "local", "real.go"),
			opts: suppression.Options{Ignored: []string{"local/"}}, at: "main.go",
		},
	} {
		t.Run(name, func(t *testing.T) {
			row.files["go.mod"] = fixtureMod
			dir := goProject(t, row.files)
			symlink(t, dir, row.target, filepath.FromSlash(row.link))
			if got := unread(t, dir, row.opts); !slices.Equal(got, []string{row.at}) {
				t.Errorf("got %v, want %v", got, row.at)
			}
		})
	}
}

// go reads the imports of a file whatever else is wrong with it, and loads what they name.
func TestScanReportsTheImportsOfAFileThatDoesNotParse(t *testing.T) {
	const broken = "package main\n\nimport _ \"example.com/fixture/shown\"\n\nfunc main() {\n\tx :=\n}\n"
	for name, linked := range map[string]bool{"a file": false, "a linked file": true} {
		t.Run(name, func(t *testing.T) {
			files := map[string]string{"go.mod": fixtureMod, "local/real/real.go": heldSource}
			if linked {
				files["source/main.txt"] = broken
			} else {
				files["main.go"] = broken
			}
			dir := goProject(t, files)
			if linked {
				symlink(t, dir, filepath.Join("source", "main.txt"), "main.go")
			}
			symlink(t, dir, filepath.Join("local", "real"), "shown")
			got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}})
			if !slices.Equal(got, []string{"main.go"}) {
				t.Errorf("got %v, want main.go", got)
			}
		})
	}
}

// The parser gives up on a file with many errors, or one nested too deep, and keeps nothing of
// it; go still reads its imports.
func TestScanReportsTheImportsOfAFileTheParserGivesUpOn(t *testing.T) {
	const header = "package main\n\nimport _ \"example.com/fixture/shown\"\n\n"
	for name, body := range map[string]string{
		"many errors":  "func f() {\n" + strings.Repeat("\tif ) {}\n", 30) + "}\n",
		"deep nesting": "var x = " + strings.Repeat("(", 200000) + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := goProject(t, map[string]string{"go.mod": fixtureMod, "main.go": header + body, "local/real/real.go": heldSource})
			symlink(t, dir, filepath.Join("local", "real"), "shown")
			got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}})
			if !slices.Equal(got, []string{"main.go"}) {
				t.Errorf("got %v, want main.go", got)
			}
		})
	}
}

// ./... takes a package whose own directory is named vendor, so go test builds its tests.
func TestScanReportsATestLinkOfAPackageNamedVendor(t *testing.T) {
	dir := goProject(t, map[string]string{
		"go.mod": fixtureMod, "main.go": importing("example.com/fixture/pkg/vendor"),
		"local/real": heldSource, "pkg/vendor/other.go": heldSource,
	})
	symlink(t, dir, filepath.Join("..", "..", "local", "real"), filepath.FromSlash("pkg/vendor/real_test.go"))
	got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}, Exclude: []string{"pkg/vendor"}})
	if !slices.Equal(got, []string{"main.go"}) {
		t.Errorf("got %v, want main.go", got)
	}
}

// go builds more kinds of file than Go, C and assembly from a package directory.
func TestScanReportsALinkOfEveryKindGoBuilds(t *testing.T) {
	for _, extension := range []string{
		".go", ".c", ".cc", ".cpp", ".cxx", ".m", ".h", ".hh", ".hpp", ".hxx",
		".f", ".F", ".for", ".f90", ".s", ".S", ".sx", ".swig", ".swigcxx", ".syso",
	} {
		t.Run(extension, func(t *testing.T) {
			dir := goProject(t, map[string]string{
				"go.mod": fixtureMod, "main.go": importing("example.com/fixture/testdata/held"),
				"local/real": heldSource, "testdata/held/other.go": heldSource,
			})
			symlink(t, dir, filepath.Join("..", "..", "local", "real"), filepath.FromSlash("testdata/held/real"+extension))
			got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}})
			if !slices.Equal(got, []string{"main.go"}) {
				t.Errorf("got %v, want main.go", got)
			}
		})
	}
}

// go ignores a file whose name starts with "_" or ".", and builds no test file of a package it
// imports from testdata or a vendor tree.
func TestScanPassesOverAFileOfAnImportThatGoDoesNotBuild(t *testing.T) {
	for name, link := range map[string]string{
		"an underscore name":      "testdata/held/_real.go",
		"a dot name":              "testdata/held/.#real.go",
		"a test under testdata":   "testdata/held/real_test.go",
		"a test under a vendor":   "vendor/example.com/dep/real_test.go",
		"an underscore in vendor": "vendor/example.com/dep/_real.c",
	} {
		t.Run(name, func(t *testing.T) {
			imported := "example.com/fixture/testdata/held"
			if strings.HasPrefix(link, "vendor/") {
				imported = "example.com/dep"
			}
			dir := goProject(t, map[string]string{
				"go.mod": fixtureMod, "main.go": importing(imported), "local/real": heldSource,
				"testdata/held/other.go": heldSource, "vendor/example.com/dep/other.go": heldSource,
			})
			up := strings.Repeat("../", strings.Count(link, "/"))
			symlink(t, dir, filepath.FromSlash(up+"local/real"), filepath.FromSlash(link))
			if got := unread(t, dir, suppression.Options{Ignored: []string{"local/"}}); len(got) != 0 {
				t.Errorf("got %v, want nothing", got)
			}
		})
	}
}

// A link that leads to files the project holds, and a link that nothing imports, are no finding;
// nor is a directory outside the project that a replace directive names without a link.
func TestScanPassesOverAnImportThatReadsNothingWithheld(t *testing.T) {
	ignored := suppression.Options{Ignored: []string{"local/"}}
	t.Run("a link to a directory the project holds", func(t *testing.T) {
		dir := goProject(t, map[string]string{
			"go.mod": fixtureMod, "main.go": importing("example.com/fixture/shown"), "real/real.go": heldSource,
		})
		symlink(t, dir, "real", "shown")
		if got := unread(t, dir, ignored); len(got) != 0 {
			t.Errorf("got %v, want nothing", got)
		}
	})
	t.Run("a link nothing imports", func(t *testing.T) {
		dir := goProject(t, map[string]string{
			"go.mod": fixtureMod, "main.go": "package main\n\nfunc main() {}\n", "local/real/real.go": heldSource,
		})
		symlink(t, dir, filepath.Join("local", "real"), "shown")
		if got := unread(t, dir, ignored); len(got) != 0 {
			t.Errorf("got %v, want nothing", got)
		}
	})
	t.Run("a replace directive out of the project", func(t *testing.T) {
		outside := goProject(t, map[string]string{"go.mod": "module example.com/dep\n\ngo 1.26\n", "dep.go": heldSource})
		dir := goProject(t, map[string]string{
			"go.mod":  fixtureMod + "\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => " + filepath.ToSlash(outside) + "\n",
			"main.go": importing("example.com/dep"),
		})
		if got := unread(t, dir, ignored); len(got) != 0 {
			t.Errorf("got %v, want nothing", got)
		}
	})
}
