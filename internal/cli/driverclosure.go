package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/LongTermSupport/go-qa-ci/internal/config"
	"github.com/LongTermSupport/go-qa-ci/internal/runners"
)

// driverFields are the go list fields that name the files a package is built from. Test files
// (TestGoFiles, XTestGoFiles) are left out on purpose: they are not compiled into the analyzer
// driver, so no change to one can change a verdict. The ignored files are kept: another platform
// builds them, and a change there is a rule change on that platform.
const driverFields = "Dir,Standard,GoFiles,CgoFiles,CFiles,CXXFiles,MFiles,HFiles,SFiles,SwigFiles,SwigCXXFiles,SysoFiles,EmbedFiles,IgnoredGoFiles,IgnoredOtherFiles"

type listedPackage struct {
	Dir                                                    string
	Standard                                               bool
	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles    []string
	SFiles, SwigFiles, SwigCXXFiles, SysoFiles, EmbedFiles []string
	IgnoredGoFiles, IgnoredOtherFiles                      []string
}

func (p listedPackage) files() [][]string {
	return [][]string{
		p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.SFiles, p.SwigFiles,
		p.SwigCXXFiles, p.SysoFiles, p.EmbedFiles, p.IgnoredGoFiles, p.IgnoredOtherFiles,
	}
}

// driverClosure is the project-relative files the analyzer driver binary is built from: the
// non-test files of the driver package and of every package of the project it links. A change to
// any of them can change what the analyzers report on files the change did not touch; a change to
// a test file, a fixture under testdata or anything else of the module cannot.
func driverClosure(ctx context.Context, rootPath string, analyzers config.Analyzers) ([]string, error) {
	out, err := runners.Capture(ctx, analyzers.BuildDir(rootPath), "go", "list", "-deps", "-json="+driverFields, analyzers.Driver)
	if err != nil {
		return nil, fmt.Errorf("listing the analyzer driver's packages: %w", err)
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("listing the analyzer driver's packages: go list exited %d: %s", out.Code, strings.TrimSpace(out.Stderr))
	}
	var files []string
	decoder := json.NewDecoder(strings.NewReader(out.Stdout))
	for decoder.More() {
		var pkg listedPackage
		if err = decoder.Decode(&pkg); err != nil {
			return nil, fmt.Errorf("reading go list output: %w", err)
		}
		if pkg.Standard {
			continue
		}
		for _, names := range pkg.files() {
			for _, name := range names {
				rel, relErr := filepath.Rel(rootPath, filepath.Join(pkg.Dir, name))
				if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
					continue // a dependency outside the project: go.mod and go.sum cover it
				}
				files = append(files, filepath.ToSlash(rel))
			}
		}
	}
	return files, nil
}
