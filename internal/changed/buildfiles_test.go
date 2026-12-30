package changed_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// go takes a directory called vendor as a package where nothing is below it, and builds assembly,
// C and header files into the package of their directory.
func TestAChangeGoBuildsRunsItsPackage(t *testing.T) {
	for name, row := range map[string]struct {
		files  map[string]string
		change string
		remove bool
		want   string
	}{
		"a package named vendor": {
			files:  map[string]string{"shop/vendor/vendor.go": "package vendor\n"},
			change: "shop/vendor/vendor.go", want: "./shop/vendor",
		},
		"assembly": {
			files:  map[string]string{"asm/asm.go": "package asm\n", "asm/x.s": "// one\n"},
			change: "asm/x.s", want: "./asm",
		},
		"header": {
			files:  map[string]string{"asm/asm.go": "package asm\n", "asm/x.s": "// one\n", "asm/x.h": "// one\n"},
			change: "asm/x.h", want: "./asm",
		},
		"C": {
			files:  map[string]string{"c/c.go": "package c\n\nimport \"C\"\n", "c/x.c": "// one\n"},
			change: "c/x.c", want: "./c",
		},
		"removed assembly": {
			files:  map[string]string{"asm/asm.go": "package asm\n", "asm/x.s": "// one\n"},
			change: "asm/x.s", remove: true, want: "./asm",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := project(t)
			for file, text := range row.files {
				write(t, dir, file, text)
			}
			git(t, dir, "add", "-A")
			git(t, dir, "commit", "-m", "add")
			if row.remove {
				if err := os.Remove(filepath.Join(dir, filepath.FromSlash(row.change))); err != nil {
					t.Fatal(err)
				}
			} else {
				write(t, dir, row.change, row.files[row.change]+"// two\n")
			}
			plan := compute(t, dir, "")
			if !plan.Narrow() || !slices.Equal(plan.Packages[""], []string{row.want}) {
				t.Fatalf("plan %+v", plan)
			}
		})
	}
}
