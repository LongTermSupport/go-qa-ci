package testreads

import (
	"go/ast"
	"go/token"
)

// span is where a function's own name stands for it.
type span struct {
	from, to token.Pos
}

// locals are the names a function declares of its own, each with where it stands.
type locals struct {
	spans map[string][]span
	// open are the nodes the reading is inside, outermost first.
	open []ast.Node
}

func localNames(fn *ast.FuncDecl) locals {
	found := locals{spans: map[string][]span{}}
	ast.Inspect(fn, func(node ast.Node) bool {
		if node == nil {
			found.open = found.open[:len(found.open)-1]
			return false
		}
		found.declared(fn, node)
		found.open = append(found.open, node)
		return true
	})
	return found
}

// closureNames are the parameters of the closures of a function, each within its closure.
func closureNames(fn *ast.FuncDecl) locals {
	found := locals{spans: map[string][]span{}}
	ast.Inspect(fn, func(node ast.Node) bool {
		if closure, ok := node.(*ast.FuncLit); ok {
			found.fields(closure.Type.Params, closure.Body, closure)
		}
		return true
	})
	return found
}

// declared records the names node declares.
func (l *locals) declared(fn *ast.FuncDecl, node ast.Node) {
	switch n := node.(type) {
	case *ast.FuncDecl:
		l.fields(n.Recv, n.Body, n)
		l.fields(n.Type.Params, n.Body, n)
		l.fields(n.Type.Results, n.Body, n)
	case *ast.FuncLit:
		l.fields(n.Type.Params, n.Body, n)
		l.fields(n.Type.Results, n.Body, n)
	case *ast.AssignStmt:
		if n.Tok == token.DEFINE {
			for _, target := range n.Lhs {
				l.add(target, n.End(), l.end(fn))
			}
		}
	case *ast.ValueSpec:
		for _, name := range n.Names {
			l.add(name, n.End(), l.end(fn))
		}
	case *ast.RangeStmt:
		if n.Tok == token.DEFINE {
			l.add(n.Key, n.Body.Pos(), n.End())
			l.add(n.Value, n.Body.Pos(), n.End())
		}
	}
}

func (l *locals) fields(fields *ast.FieldList, body *ast.BlockStmt, of ast.Node) {
	if fields == nil || body == nil {
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			l.add(name, body.Pos(), of.End())
		}
	}
}

func (l *locals) add(expr ast.Expr, from, to token.Pos) {
	if name, ok := expr.(*ast.Ident); ok {
		// The declaring name is the function's own too, though its scope begins after it.
		l.spans[name.Name] = append(l.spans[name.Name], span{from: name.Pos(), to: name.End()}, span{from: from, to: to})
	}
}

// end is where the innermost block, or statement with a scope of its own, ends.
func (l *locals) end(fn *ast.FuncDecl) token.Pos {
	for i := len(l.open) - 1; i >= 0; i-- {
		switch l.open[i].(type) {
		case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.CaseClause, *ast.CommClause:
			return l.open[i].End()
		}
	}
	return fn.End()
}

// at is where the scope of the innermost declaration holding name begins.
func (l locals) at(name *ast.Ident) (token.Pos, bool) {
	from := token.NoPos
	for _, held := range l.spans[name.Name] {
		if name.Pos() >= held.from && name.Pos() < held.to && held.from > from {
			from = held.from
		}
	}
	return from, from.IsValid()
}

// own reports whether name, written there, is one of the function's own.
func (l locals) own(name *ast.Ident) bool {
	for _, at := range l.spans[name.Name] {
		if name.Pos() >= at.from && name.Pos() < at.to {
			return true
		}
	}
	return false
}
