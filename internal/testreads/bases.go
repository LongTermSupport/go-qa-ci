package testreads

import (
	"go/ast"
	"go/token"
	"path"
	"strings"
)

// A path is often built on a base held by name. A base whose value is written in the package, as a
// constant, a variable or what a helper returns, is followed. One that is found while the test runs
// (the working directory, the caller's file, a search for go.mod) cannot be, and a path built on
// it is reported for the package to answer with a declaration.

type kind int

const (
	unknown kind = iota
	constant
	atRunTime
)

// held is what an expression holds, as far as it can be told without running it.
type held struct {
	kind kind
	// text is a constant's value.
	text string
	// named is a constant that came through a name, which constantPaths does not see.
	named bool
	// source names how a found value is found.
	source string
}

// scope is what the names of one package, or of one function over it, hold.
type scope struct {
	names map[string]held
	outer *scope
	funcs map[string]*ast.FuncDecl
	// results caches what each function gives, shared by the scopes of one package.
	results map[*ast.FuncDecl]held
}

func (s *scope) lookup(name string) held {
	for at := s; at != nil; at = at.outer {
		if v, ok := at.names[name]; ok {
			return v
		}
	}
	return held{}
}

// bind records what name holds. A name given two different values holds neither, and one that was
// ever found at run time stays so.
func (s *scope) bind(name string, v held) {
	if name == "_" {
		return
	}
	old, bound := s.names[name]
	switch {
	case !bound || v.kind == atRunTime:
		s.names[name] = v
	case old.kind == atRunTime:
	case old.kind != v.kind || old.text != v.text:
		s.names[name] = held{}
	}
}

// packageScope holds the constants, variables and functions of the files, which are the test files
// of one package name.
func packageScope(files []*ast.File) *scope {
	top := &scope{names: map[string]held{}, funcs: map[string]*ast.FuncDecl{}, results: map[*ast.FuncDecl]held{}}
	var specs []*ast.ValueSpec
	for _, file := range files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					top.funcs[d.Name.Name] = d
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					if values, ok := spec.(*ast.ValueSpec); ok {
						specs = append(specs, values)
					}
				}
			}
		}
	}
	// Twice, so that a name defined from one declared later is followed.
	for range 2 {
		// A helper's result may read these names, so what the first round cached is dropped.
		clear(top.results)
		values := &scope{names: map[string]held{}, outer: top, funcs: top.funcs, results: top.results}
		for _, spec := range specs {
			values.spec(spec)
		}
		top.names = values.names
	}
	clear(top.results)
	return top
}

func (s *scope) spec(spec *ast.ValueSpec) {
	names := make([]ast.Expr, len(spec.Names))
	for i, name := range spec.Names {
		names[i] = name
	}
	s.assign(names, spec.Values)
}

func (s *scope) assign(left, right []ast.Expr) {
	if len(right) == 0 {
		return
	}
	for i, target := range left {
		name, ok := target.(*ast.Ident)
		if !ok {
			continue
		}
		switch {
		case len(right) == len(left):
			s.bind(name.Name, s.eval(right[i]))
		default:
			// One call filling several names: its first result is the value, and every result of
			// a run-time finding is part of it.
			v := s.eval(right[0])
			if i == 0 || v.kind == atRunTime {
				s.bind(name.Name, v)
			} else {
				s.bind(name.Name, held{})
			}
		}
	}
}

// function is the scope inside fn. Its parameters hold nothing that can be told.
func (s *scope) function(fn *ast.FuncDecl) *scope {
	inner := &scope{names: map[string]held{}, outer: s, funcs: s.funcs, results: s.results}
	ast.Inspect(fn, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.Field:
			for _, name := range n.Names {
				inner.names[name.Name] = held{}
			}
		case *ast.AssignStmt:
			if n.Tok == token.ASSIGN || n.Tok == token.DEFINE {
				inner.assign(n.Lhs, n.Rhs)
			}
		case *ast.ValueSpec:
			inner.spec(n)
		}
		return true
	})
	return inner
}

// result is what a call of the package's function fn gives: found at run time if any return is,
// and the value of its only return otherwise.
func (s *scope) result(fn *ast.FuncDecl) held {
	if known, ok := s.results[fn]; ok {
		return known
	}
	// Nothing is known of a function while it is being read, which ends a cycle.
	s.results[fn] = held{}
	result := s.returned(fn)
	s.results[fn] = result
	return result
}

func (s *scope) returned(fn *ast.FuncDecl) held {
	if fn.Body == nil {
		return held{}
	}
	// A function sees the package's names, not those of its caller.
	top := s
	for top.outer != nil {
		top = top.outer
	}
	inner := top.function(fn)
	var returns []held
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if _, literal := node.(*ast.FuncLit); literal {
			return false
		}
		if ret, ok := node.(*ast.ReturnStmt); ok && len(ret.Results) > 0 {
			returns = append(returns, inner.eval(ret.Results[0]))
		}
		return true
	})
	for _, v := range returns {
		if v.kind == atRunTime {
			return v
		}
	}
	if len(returns) != 1 {
		return held{}
	}
	only := returns[0]
	only.named = true
	return only
}

func (s *scope) eval(expr ast.Expr) held {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if text, ok := stringOf(e); ok {
			return held{kind: constant, text: text}
		}
	case *ast.Ident:
		v := s.lookup(e.Name)
		v.named = true
		return v
	case *ast.ParenExpr:
		return s.eval(e.X)
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			break
		}
		left, right := s.eval(e.X), s.eval(e.Y)
		switch {
		case left.kind == atRunTime:
			return left
		case left.kind == constant && right.kind == constant:
			return held{kind: constant, text: left.text + right.text, named: left.named || right.named}
		}
	case *ast.CallExpr:
		return s.call(e)
	}
	return held{}
}

func (s *scope) call(call *ast.CallExpr) held {
	if name, ok := call.Fun.(*ast.Ident); ok {
		if fn, declared := s.funcs[name.Name]; declared {
			return s.result(fn)
		}
		return held{}
	}
	switch qualified(call) {
	case "os.Getwd", "runtime.Caller":
		return held{kind: atRunTime, source: qualified(call)}
	case "filepath.Join", "path.Join":
		return s.join(call.Args)
	case "filepath.Abs":
		if len(call.Args) != 1 {
			break
		}
		v := s.eval(call.Args[0])
		if v.kind == constant && path.Clean(v.text) == "." {
			return held{kind: atRunTime, source: "filepath.Abs"}
		}
		return v
	case "filepath.Dir", "path.Dir":
		if len(call.Args) != 1 {
			break
		}
		v := s.eval(call.Args[0])
		if v.kind == constant {
			v.text = path.Dir(v.text)
		}
		return v
	case "filepath.Clean", "path.Clean", "filepath.FromSlash", "filepath.ToSlash", "filepath.EvalSymlinks":
		if len(call.Args) == 1 {
			return s.eval(call.Args[0])
		}
	}
	return held{}
}

func (s *scope) join(args []ast.Expr) held {
	var parts []string
	var named bool
	for i, arg := range args {
		v := s.eval(arg)
		if i == 0 && v.kind == atRunTime {
			return v
		}
		if v.kind != constant {
			return held{}
		}
		parts = append(parts, v.text)
		named = named || v.named
	}
	return held{kind: constant, text: path.Join(parts...), named: named}
}

// qualified is "package.Function" for a call written that way, and "" otherwise.
func qualified(call *ast.CallExpr) string {
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := selector.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return pkg.Name + "." + selector.Sel.Name
}

// built is what the paths a file builds on a base come to.
type built struct {
	// paths are those on a base held by name.
	paths []writtenPath
	// unfollowed is the first on a base found at run time.
	unfollowed *writtenBase
}

type writtenBase struct {
	source string
	pos    token.Pos
}

// based judges every path the file builds on a base.
func based(top *scope, file *ast.File) built {
	var out built
	for _, decl := range file.Decls {
		in := top
		if fn, ok := decl.(*ast.FuncDecl); ok {
			in = top.function(fn)
		}
		ast.Inspect(decl, func(node ast.Node) bool {
			if base, rest, pos := baseOf(node); base != nil {
				out.judge(in, base, rest, pos)
			}
			return true
		})
	}
	return out
}

// judge records the path built on base with rest after it.
func (b *built) judge(in *scope, base ast.Expr, rest []ast.Expr, pos token.Pos) {
	v := in.eval(base)
	switch {
	case v.kind == atRunTime:
		if b.unfollowed == nil && (len(rest) == 0 || !startsInTestdata(in.eval(rest[0]))) {
			b.unfollowed = &writtenBase{source: v.source, pos: pos}
		}
	case v.kind == constant && v.named:
		parts := in.leading(v.text, rest)
		if joined := path.Join(parts...); len(parts) > 1 && !path.IsAbs(joined) {
			b.paths = append(b.paths, writtenPath{path: joined, pos: pos})
		}
	}
}

// leading is base followed by as many of rest as are constants.
func (s *scope) leading(base string, rest []ast.Expr) []string {
	parts := []string{base}
	for _, arg := range rest {
		part := s.eval(arg)
		if part.kind != constant {
			break
		}
		parts = append(parts, part.text)
	}
	return parts
}

// baseOf is the base a node builds a path on, what follows it, and where.
func baseOf(node ast.Node) (base ast.Expr, rest []ast.Expr, pos token.Pos) {
	switch n := node.(type) {
	case *ast.CallExpr:
		name := qualified(n)
		if (name == "filepath.Join" || name == "path.Join") && len(n.Args) > 1 {
			return n.Args[0], n.Args[1:], n.Pos()
		}
	case *ast.BinaryExpr:
		if text, ok := n.Y.(*ast.BasicLit); ok && n.Op == token.ADD {
			if after, isString := stringOf(text); isString && strings.HasPrefix(after, "/") {
				return n.X, []ast.Expr{n.Y}, n.Pos()
			}
		}
	}
	return nil, nil, token.NoPos
}

// startsInTestdata reports whether a following part is the package's testdata, which a change
// selects anyway.
func startsInTestdata(v held) bool {
	first, _, _ := strings.Cut(strings.TrimPrefix(v.text, "/"), "/")
	return v.kind == constant && first == "testdata"
}
