package tools

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"strings"
)

// toolsConstraint is the build constraint of the tools.go convention: imports that pin a tool's
// version and are never built. Only this whole line is recognised, so a file with any other
// constraint counts as Go that a build may take.
const toolsConstraint = "//go:build tools"

// needsToolsTag reports whether no build takes the Go file without the tools tag. A file that does
// not read or parse is not said to.
func needsToolsTag(project fs.FS, name string) bool {
	data, readErr := fs.ReadFile(project, name)
	if readErr != nil {
		return false
	}
	// go skips a byte order mark, which would otherwise count as something before the constraint.
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	files := token.NewFileSet()
	file, parseErr := parser.ParseFile(files, name, data, parser.PackageClauseOnly|parser.ParseComments)
	if parseErr != nil {
		return false
	}
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, comment := range group.List {
			// go reads no constraint that shares its line with something before it.
			at := files.PositionFor(comment.Pos(), false)
			alone := strings.TrimSpace(string(data[at.Offset-at.Column+1:at.Offset])) == ""
			if alone && strings.TrimSpace(comment.Text) == toolsConstraint {
				return true
			}
		}
	}
	return false
}
