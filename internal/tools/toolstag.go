package tools

import (
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
)

// toolsTag is the build tag of the tools.go convention: imports that pin a tool's version and are
// never built.
const toolsTag = "tools"

// needsToolsTag reports whether no build takes the Go file without the tools tag. A file that does
// not read or parse is not said to.
func needsToolsTag(project fs.FS, name string) bool {
	data, readErr := fs.ReadFile(project, name)
	if readErr != nil {
		return false
	}
	file, parseErr := parser.ParseFile(token.NewFileSet(), name, data, parser.PackageClauseOnly|parser.ParseComments)
	if parseErr != nil {
		return false
	}
	for _, group := range file.Comments {
		if group.Pos() > file.Package {
			break
		}
		for _, comment := range group.List {
			if !constraint.IsGoBuild(comment.Text) {
				continue
			}
			expr, exprErr := constraint.Parse(comment.Text)
			return exprErr == nil && requiresTools(expr)
		}
	}
	return false
}

// requiresTools reports whether expr is false wherever the tools tag is not set, as far as its
// ands and ors show; a negation is not said to require it.
func requiresTools(expr constraint.Expr) bool {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		return e.Tag == toolsTag
	case *constraint.AndExpr:
		return requiresTools(e.X) || requiresTools(e.Y)
	case *constraint.OrExpr:
		return requiresTools(e.X) && requiresTools(e.Y)
	default:
		return false
	}
}
