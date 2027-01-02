package testreads

import (
	"go/ast"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"
)

// A path is often built on a base held by name. A base whose value is written in the module, as a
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
	// source names how a value found at run time is found.
	source string
}

// unit is the files of one package that are read for what their names hold.
type unit struct {
	name    string
	funcs   map[string]*ast.FuncDecl
	imports map[string]*unit
	top     *scope
	// results caches what each function gives, reaches how it finds a place at run time, and
	// moves where it changes to a temporary directory.
	results map[*ast.FuncDecl]held
	reaches map[*ast.FuncDecl]string
	moves   map[*ast.FuncDecl]move
}

// scope is what the names of a unit, or of one function of it, hold.
type scope struct {
	names map[string]held
	outer *scope
	of    *unit
	// temporary is where the function's working directory is a temporary one.
	temporary move
	// closures are the parameters of the function's closures, each its own within its closure,
	// and inClosure what each closure assigns to them.
	closures  locals
	inClosure map[token.Pos]*scope
}

// newUnit reads the declarations of the files of one package. imports are the module's packages
// they import, by the name the files use.
func newUnit(files []*ast.File, imports map[string]*unit) *unit {
	u := &unit{
		funcs: map[string]*ast.FuncDecl{}, imports: imports,
		results: map[*ast.FuncDecl]held{}, reaches: map[*ast.FuncDecl]string{}, moves: map[*ast.FuncDecl]move{},
	}
	u.top = &scope{names: map[string]held{}, of: u}
	var specs []*ast.ValueSpec
	var setups []*ast.FuncDecl
	for _, file := range files {
		u.name = file.Name.Name
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				switch {
				case d.Recv != nil:
				case d.Name.Name == "init" || d.Name.Name == "TestMain":
					setups = append(setups, d)
				default:
					u.funcs[d.Name.Name] = d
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
	u.declare(specs)
	u.setUp(specs, setups)
	return u
}

// declare binds the package's constants and variables, twice, so that a name defined from one
// declared later is followed.
func (u *unit) declare(specs []*ast.ValueSpec) {
	for range 2 {
		// A helper's result may read these names, so what was cached before is dropped.
		clear(u.results)
		values := &scope{names: map[string]held{}, outer: u.top, of: u}
		for _, spec := range specs {
			values.spec(spec)
		}
		u.top.names = values.names
	}
	clear(u.results)
}

// setUp binds what init and TestMain give the package's variables.
func (u *unit) setUp(specs []*ast.ValueSpec, setups []*ast.FuncDecl) {
	variables := map[string]bool{}
	for _, spec := range specs {
		for _, name := range spec.Names {
			variables[name.Name] = true
		}
	}
	for _, fn := range setups {
		inner := u.top.function(fn)
		ast.Inspect(fn, func(node ast.Node) bool {
			if assign, ok := node.(*ast.AssignStmt); ok && assign.Tok == token.ASSIGN {
				given := &scope{names: map[string]held{}, outer: inner, of: u, closures: inner.closures, inClosure: inner.inClosure}
				given.assign(assign.Lhs, assign.Rhs)
				for name, v := range given.names {
					if variables[name] {
						u.top.bind(name, v)
					}
				}
			}
			return true
		})
	}
	clear(u.results)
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

// holding is where what name is given is recorded: the scope itself, or for a closure's own
// parameter one of that closure's, since the name outside it keeps what it holds.
func (s *scope) holding(name *ast.Ident) *scope {
	at, own := s.closures.at(name)
	if !own {
		return s
	}
	if s.inClosure[at] == nil {
		s.inClosure[at] = &scope{names: map[string]held{}, of: s.of}
	}
	return s.inClosure[at]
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
		into := s.holding(name)
		if len(right) == len(left) {
			into.bind(name.Name, s.eval(right[i]))
			continue
		}
		// One call filling several names: its first result is the value, and every result of a
		// run-time finding is part of it.
		v := s.eval(right[0])
		if i > 0 && v.kind != atRunTime {
			v = held{}
		}
		into.bind(name.Name, v)
	}
}

// function is the scope inside fn.
func (s *scope) function(fn *ast.FuncDecl) *scope {
	inner := &scope{names: map[string]held{}, outer: s, of: s.of, temporary: s.of.move(fn), closures: closureNames(fn), inClosure: map[token.Pos]*scope{}}
	inner.unknownFields(fn.Recv)
	inner.unknownFields(fn.Type.Params)
	if fn.Body == nil {
		return inner
	}
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		inner.statement(node)
		return true
	})
	// A named result nothing assigns is not a name of the package.
	if fn.Type.Results != nil {
		for _, field := range fn.Type.Results.List {
			for _, name := range field.Names {
				inner.bind(name.Name, inner.names[name.Name])
			}
		}
	}
	return inner
}

// unknownFields binds parameters, which hold nothing that can be told.
func (s *scope) unknownFields(fields *ast.FieldList) {
	if fields == nil {
		return
	}
	for _, field := range fields.List {
		for _, name := range field.Names {
			s.names[name.Name] = held{}
		}
	}
}

func (s *scope) statement(node ast.Node) {
	switch n := node.(type) {
	case *ast.AssignStmt:
		if n.Tok == token.ASSIGN || n.Tok == token.DEFINE {
			s.assign(n.Lhs, n.Rhs)
		}
		if name, ok := n.Lhs[0].(*ast.Ident); ok && n.Tok == token.ADD_ASSIGN {
			s.holding(name).names[name.Name] = added(s.eval(n.Lhs[0]), s.eval(n.Rhs[0]))
		}
	case *ast.RangeStmt:
		over := s.eval(n.X)
		if over.kind != atRunTime {
			over = held{}
		}
		for _, target := range []ast.Expr{n.Key, n.Value} {
			if name, ok := target.(*ast.Ident); ok {
				s.holding(name).bind(name.Name, over)
			}
		}
	case *ast.ValueSpec:
		s.spec(n)
	}
}

// move is where a function changes to a temporary directory.
type move struct {
	// from is the first such change, made by the function or by a helper it calls: after it the
	// working directory is no place of the project.
	from token.Pos
	// lasts is set where the directory is still the temporary one when the function returns.
	lasts bool
	// subtests are the changes made in a subtest, each to that subtest's end: its parent is not
	// taken to have moved.
	subtests []span
}

// covers reports whether the working directory at pos is a temporary one.
func (m move) covers(pos token.Pos) bool {
	return m.from.IsValid() && pos > m.from || slices.ContainsFunc(m.subtests, func(s span) bool { return pos > s.from && pos < s.to })
}

// move reads where fn changes to a temporary directory. A helper's change counts only where it
// lasts: one made on every call, with no change back.
func (u *unit) move(fn *ast.FuncDecl) move {
	if known, ok := u.moves[fn]; ok {
		return known
	}
	u.moves[fn] = move{}
	temporary := map[string]bool{}
	isTemporary := func(expr ast.Expr) bool {
		if name, ok := expr.(*ast.Ident); ok {
			return temporary[name.Name]
		}
		call, ok := expr.(*ast.CallExpr)
		return ok && (method(call) == "TempDir" || qualified(call) == "os.MkdirTemp")
	}
	var result move
	var changes []token.Pos
	subtests := subtestSpans(fn)
	back := false
	ast.Inspect(fn, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			if name, ok := n.Lhs[0].(*ast.Ident); ok && len(n.Rhs) == 1 && isTemporary(n.Rhs[0]) {
				temporary[name.Name] = true
			}
		case *ast.CallExpr:
			if method(n) == "Cleanup" {
				// What it is given runs when the test ends: it changes nothing back before that.
				return false
			}
			chdir := method(n) == "Chdir" && len(n.Args) == 1
			back = back || chdir && !isTemporary(n.Args[0])
			if chdir && isTemporary(n.Args[0]) || u.changesInside(n) {
				if end := endOfSubtest(subtests, n.Pos()); end.IsValid() {
					result.subtests = append(result.subtests, span{from: n.Pos(), to: end})
				} else {
					changes = append(changes, n.Pos())
				}
			}
		}
		return true
	})
	if len(changes) > 0 {
		result.from, result.lasts = changes[0], !back && anyAlways(fn.Body, changes)
	}
	u.moves[fn] = result
	return result
}

// subtestSpans are the closures the function runs as subtests: written at the call of Run, or
// held by a name given to it.
func subtestSpans(fn *ast.FuncDecl) []span {
	var found []span
	add := func(closure *ast.FuncLit) {
		found = append(found, span{from: closure.Pos(), to: closure.End()})
	}
	run, called := map[string]bool{}, map[string]bool{}
	ast.Inspect(fn, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name, isName := call.Fun.(*ast.Ident); isName {
			called[name.Name] = true
		}
		if method(call) != "Run" {
			return true
		}
		for _, arg := range call.Args {
			switch given := arg.(type) {
			case *ast.FuncLit:
				add(given)
			case *ast.Ident:
				run[given.Name] = true
			}
		}
		return true
	})
	// A closure also called by its name runs in the function's own test too.
	for _, given := range namedClosures(fn) {
		if run[given.name] && !called[given.name] {
			add(given.closure)
		}
	}
	return found
}

// namedClosure is a closure and the name it is given.
type namedClosure struct {
	name    string
	closure *ast.FuncLit
}

// namedClosures is each closure the function gives a name.
func namedClosures(fn *ast.FuncDecl) []namedClosure {
	var found []namedClosure
	give := func(name, value ast.Expr) {
		ident, isName := name.(*ast.Ident)
		if closure, isClosure := value.(*ast.FuncLit); isName && isClosure {
			found = append(found, namedClosure{name: ident.Name, closure: closure})
		}
	}
	ast.Inspect(fn, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.AssignStmt:
			for i := range min(len(n.Lhs), len(n.Rhs)) {
				give(n.Lhs[i], n.Rhs[i])
			}
		case *ast.ValueSpec:
			for i := range min(len(n.Names), len(n.Values)) {
				give(n.Names[i], n.Values[i])
			}
		}
		return true
	})
	return found
}

// endOfSubtest is where the innermost subtest holding pos ends; invalid where none does.
func endOfSubtest(subtests []span, pos token.Pos) token.Pos {
	var innermost span
	for _, s := range subtests {
		if pos >= s.from && pos < s.to && s.from > innermost.from {
			innermost = s
		}
	}
	return innermost.to
}

// anyAlways reports whether one of the positions is in what every run of the body evaluates: a
// statement of its own, not one of a branch, a loop or a closure.
func anyAlways(body *ast.BlockStmt, at []token.Pos) bool {
	if body == nil {
		return false
	}
	for _, statement := range body.List {
		var always []ast.Node
		switch n := statement.(type) {
		case *ast.ExprStmt, *ast.AssignStmt, *ast.DeclStmt:
			always = []ast.Node{n}
		case *ast.IfStmt:
			if n.Init != nil {
				always = append(always, n.Init)
			}
			always = append(always, n.Cond)
		}
		for _, node := range always {
			if slices.ContainsFunc(at, func(pos token.Pos) bool { return evaluatedIn(node, pos) }) {
				return true
			}
		}
	}
	return false
}

// evaluatedIn reports whether pos is in the node and in no closure of it.
func evaluatedIn(node ast.Node, pos token.Pos) bool {
	found := false
	ast.Inspect(node, func(inner ast.Node) bool {
		if _, closure := inner.(*ast.FuncLit); closure || inner == nil {
			return false
		}
		found = found || inner.Pos() == pos
		return !found
	})
	return found
}

// changesInside reports whether the function a call names leaves the test in a temporary
// directory.
func (u *unit) changesInside(call *ast.CallExpr) bool {
	of, fn := u.top.called(call)
	return fn != nil && of.move(fn).lasts
}

// result is what a call of the unit's function fn gives. A function returning a string that finds
// a place at run time, itself or through what it calls or hands on, gives one found at run time.
func (u *unit) result(fn *ast.FuncDecl) held {
	if known, ok := u.results[fn]; ok {
		return known
	}
	// Nothing is known of a function while it is being read, which ends a cycle.
	u.results[fn] = held{}
	var result held
	if source := u.reach(fn); source != "" && returnsString(fn) {
		result = held{kind: atRunTime, source: source}
	} else {
		result = u.returned(fn)
	}
	u.results[fn] = result
	return result
}

func returnsString(fn *ast.FuncDecl) bool {
	if fn.Type.Results == nil || len(fn.Type.Results.List) == 0 {
		return false
	}
	first, ok := fn.Type.Results.List[0].Type.(*ast.Ident)
	return ok && first.Name == "string"
}

// reach is how fn finds a place at run time, "" if it does not.
func (u *unit) reach(fn *ast.FuncDecl) string {
	if source, ok := u.reaches[fn]; ok {
		return source
	}
	u.reaches[fn] = ""
	reading := search{unit: u, fn: fn, own: localNames(fn), temporary: u.move(fn)}
	ast.Inspect(fn, reading.visit)
	u.reaches[fn] = reading.source
	return reading.source
}

// search reads one function for how it finds a place at run time.
type search struct {
	unit      *unit
	fn        *ast.FuncDecl
	own       locals
	temporary move
	source    string
}

// through follows a function the one being read calls or hands on.
func (f *search) through(of *unit, name string) {
	if called, ok := of.funcs[name]; ok && f.source == "" && called != f.fn {
		f.source = of.reach(called)
	}
}

// visit reads what a node uses. The names it only declares, a selected field or method and the
// key of a composite literal use nothing.
func (f *search) visit(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.SelectorExpr:
		f.selected(n)
		return false
	case *ast.KeyValueExpr:
		if _, named := n.Key.(*ast.Ident); named {
			ast.Inspect(n.Value, f.visit)
			return false
		}
	case *ast.Field:
		ast.Inspect(n.Type, f.visit)
		return false
	case *ast.Ident:
		if !f.own.own(n) {
			f.through(f.unit, n.Name)
		}
	case *ast.CallExpr:
		if qualified(n) == "filepath.Abs" && len(n.Args) == 1 && isHere(n.Args[0]) {
			f.source = "filepath.Abs"
		}
	}
	return true
}

func (f *search) selected(n *ast.SelectorExpr) {
	pkg, ok := n.X.(*ast.Ident)
	if !ok {
		ast.Inspect(n.X, f.visit)
		return
	}
	switch full := pkg.Name + "." + n.Sel.Name; {
	case full == "runtime.Caller" || (full == "os.Getwd" && !f.temporary.covers(n.Pos())):
		f.source = full
	case f.unit.imports[pkg.Name] != nil && !f.own.own(pkg):
		f.through(f.unit.imports[pkg.Name], n.Sel.Name)
	}
}

// isHere reports whether an argument is written as the working directory.
func isHere(expr ast.Expr) bool {
	literal, ok := expr.(*ast.BasicLit)
	if !ok {
		return false
	}
	text, err := strconv.Unquote(literal.Value)
	return err == nil && path.Clean(text) == "."
}

func (u *unit) returned(fn *ast.FuncDecl) held {
	if fn.Body == nil {
		return held{}
	}
	// A function sees its package's names, not those of its caller.
	inner := u.top.function(fn)
	var returns []held
	ast.Inspect(fn.Body, func(node ast.Node) bool {
		if _, literal := node.(*ast.FuncLit); literal {
			return false
		}
		if ret, ok := node.(*ast.ReturnStmt); ok {
			if result := firstResult(fn, ret); result != nil {
				returns = append(returns, inner.eval(result))
			}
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

// firstResult is the expression a return gives first, the named result for a bare return.
func firstResult(fn *ast.FuncDecl, ret *ast.ReturnStmt) ast.Expr {
	if len(ret.Results) > 0 {
		return ret.Results[0]
	}
	if fn.Type.Results == nil || len(fn.Type.Results.List) == 0 || len(fn.Type.Results.List[0].Names) == 0 {
		return nil
	}
	return fn.Type.Results.List[0].Names[0]
}

func (s *scope) eval(expr ast.Expr) held {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if text, ok := stringOf(e); ok {
			return held{kind: constant, text: text}
		}
	case *ast.Ident:
		var v held
		// A closure's parameter holds what the closure assigns it; what a call passes is not told.
		if at, own := s.closures.at(e); own {
			if within := s.inClosure[at]; within != nil {
				v = within.names[e.Name]
			}
		} else {
			v = s.lookup(e.Name)
		}
		v.named = true
		return v
	case *ast.SelectorExpr:
		if pkg, ok := e.X.(*ast.Ident); ok && s.of.imports[pkg.Name] != nil {
			v := s.of.imports[pkg.Name].top.lookup(e.Sel.Name)
			v.named = true
			return v
		}
	case *ast.ParenExpr:
		return s.eval(e.X)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			return added(s.eval(e.X), s.eval(e.Y))
		}
	case *ast.CallExpr:
		return s.call(e)
	}
	return held{}
}

// added is the value of two strings put together.
func added(left, right held) held {
	switch {
	case left.kind == atRunTime:
		return left
	case left.kind == constant && right.kind == constant:
		return held{kind: constant, text: left.text + right.text, named: left.named || right.named}
	}
	return held{}
}

// called is the function of the module a call names, and its unit.
func (s *scope) called(call *ast.CallExpr) (*unit, *ast.FuncDecl) {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return s.of, s.of.funcs[fun.Name]
	case *ast.SelectorExpr:
		if pkg, ok := fun.X.(*ast.Ident); ok && s.of.imports[pkg.Name] != nil {
			return s.of.imports[pkg.Name], s.of.imports[pkg.Name].funcs[fun.Sel.Name]
		}
	}
	return nil, nil
}

func (s *scope) call(call *ast.CallExpr) held {
	if of, fn := s.called(call); fn != nil {
		return of.result(fn)
	}
	name := qualified(call)
	switch name {
	case "os.Getwd":
		if s.temporary.covers(call.Pos()) {
			return held{}
		}
		return held{kind: atRunTime, source: name}
	case "runtime.Caller":
		return held{kind: atRunTime, source: name}
	case "filepath.Join", "path.Join":
		return s.join(call.Args)
	}
	if len(call.Args) != 1 {
		return held{}
	}
	switch name {
	case "filepath.Abs":
		v := s.eval(call.Args[0])
		if v.kind == constant && path.Clean(v.text) == "." {
			return held{kind: atRunTime, source: name}
		}
		return v
	case "filepath.Dir", "path.Dir":
		v := s.eval(call.Args[0])
		if v.kind == constant {
			v.text = path.Dir(v.text)
		}
		return v
	case "filepath.Clean", "path.Clean", "filepath.FromSlash", "filepath.ToSlash", "filepath.EvalSymlinks":
		return s.eval(call.Args[0])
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

// method is the name called on something, "" for a plain call.
func method(call *ast.CallExpr) string {
	if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
		return selector.Sel.Name
	}
	return ""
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
	// trees are the directories opened or walked.
	trees []writtenPath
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
			if call, ok := node.(*ast.CallExpr); ok {
				out.opened(in, call)
			}
			return true
		})
	}
	return out
}

// treeCalls open a directory, or walk it, so that whatever lies below it is read.
var treeCalls = []string{"os.DirFS", "os.OpenRoot", "filepath.Walk", "filepath.WalkDir"}

// opened records the relative directory a call opens or walks, where its value is known. After a
// change to a temporary directory it is no place of the project.
func (b *built) opened(in *scope, call *ast.CallExpr) {
	name := qualified(call)
	if !slices.Contains(treeCalls, name) || len(call.Args) == 0 || in.temporary.covers(call.Pos()) {
		return
	}
	if v := in.eval(call.Args[0]); v.kind == constant && !path.IsAbs(v.text) {
		b.trees = append(b.trees, writtenPath{path: path.Clean(v.text), pos: call.Pos(), call: name})
	}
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
