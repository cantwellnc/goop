package main

// Restricted-subset rules for agent-written packages (goop/agent/...).
//
//   SUB001 no package-level vars (except blank `_`), no init()
//   SUB002 no go statements, channel types/ops/select, or sync / sync/atomic imports
//   SUB003 no panic(), no unchecked x.(T) (comma-ok and type switches are fine),
//          no integer / or % unless the divisor is a non-zero constant
//   SUB004 imports limited to an allowlist; phi and time may be used for types only
//   SUB005 no direct recursion; no `for` loops except `for range` over slice/map/string/array
//   PHI005 phi.New outside goop/ingest and goop/trusted (enforced for agent packages)

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

const agentPrefix = "goop/agent/"

func isAgentPkg(path string) bool { return strings.HasPrefix(path, agentPrefix) }

// phi.New may only be called from these package-path prefixes.
func mayConstructPHI(path string) bool {
	return strings.HasPrefix(path, "goop/ingest") || strings.HasPrefix(path, "goop/trusted")
}

// allowedImports maps import path -> true when only types may be used from it.
var allowedImports = map[string]bool{
	"goop/trusted/wf":      false,
	"goop/trusted/sinklib": false,
	"goop/trusted/comb":    false,
	"goop/trusted/phi":     true,
	"strings":              false,
	"strconv":              false,
	"sort":                 false,
	"math":                 false,
	"unicode":              false,
	"time":                 true,
}

func (c *checker) subset(files []*ast.File) {
	for _, f := range files {
		c.subsetFile(f)
	}
}

func (c *checker) subsetFile(f *ast.File) {
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		switch {
		case p == "sync" || p == "sync/atomic":
			c.report(imp, "SUB002", "import %q brings shared-memory concurrency. Agent code is single-threaded; return effects instead", p)
		case bannedImports[p]: // already PHI004
		default:
			if _, ok := allowedImports[p]; !ok {
				c.report(imp, "SUB004", "import %q is not on the agent allowlist (wf, sinklib, phi types, strings, strconv, sort, math, unicode, time types). Remove it and express the need as a wf.Effect", p)
			}
		}
	}

	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				for _, s := range d.Specs {
					for _, id := range s.(*ast.ValueSpec).Names {
						if id.Name != "_" {
							c.report(id, "SUB001", "package-level var %s is mutable global state. Use a const, or pass it through State", id.Name)
						}
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				c.report(d.Name, "SUB001", "init() runs implicit code at load time. Delete it and initialise via the State passed to Step")
			}
			c.recursion(d)
		}
	}

	okAssert := map[ast.Expr]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 2 && len(n.Rhs) == 1 {
				okAssert[unparen(n.Rhs[0])] = true
			}
			if n.Tok == token.QUO_ASSIGN || n.Tok == token.REM_ASSIGN {
				c.division(n, n.Lhs[0], n.Rhs[0], n.Tok.String())
			}
		case *ast.ValueSpec:
			if len(n.Names) == 2 && len(n.Values) == 1 {
				okAssert[unparen(n.Values[0])] = true
			}
		case *ast.GoStmt:
			c.report(n, "SUB002", "go statement spawns a goroutine. Agent code must be sequential; return an effect instead")
		case *ast.SelectStmt:
			c.report(n, "SUB002", "select operates on channels. Agent code must not use channels; return an effect instead")
		case *ast.ChanType:
			c.report(n, "SUB002", "channel type. Agent code must not use channels; pass values through State/Event")
		case *ast.SendStmt:
			c.report(n, "SUB002", "channel send. Agent code must not use channels; return an effect instead")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				c.report(n, "SUB002", "channel receive. Agent code must not use channels; read from the Event instead")
			}
		case *ast.CallExpr:
			c.subsetCall(n)
		case *ast.TypeAssertExpr:
			if n.Type != nil && !okAssert[n] {
				c.report(n, "SUB003", "unchecked type assertion panics on mismatch. Use the comma-ok form `v, ok := x.(T)` or a type switch")
			}
		case *ast.BinaryExpr:
			if n.Op == token.QUO || n.Op == token.REM {
				c.division(n, n.X, n.Y, n.Op.String())
			}
		case *ast.ForStmt:
			c.report(n, "SUB005", "`for` loop has no static bound. Use `for range` over a slice/map/string/array, or a combinator (Map/Filter/Fold)")
		case *ast.RangeStmt:
			c.rangeStmt(n)
		case *ast.SelectorExpr:
			c.subsetSelector(n)
		}
		return true
	})
}

func (c *checker) rangeStmt(n *ast.RangeStmt) {
	t := c.info.TypeOf(n.X)
	if t == nil {
		return
	}
	switch u := t.Underlying().(type) {
	case *types.Slice, *types.Array, *types.Map:
		return
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return
		}
	case *types.Chan:
		c.report(n, "SUB002", "range over channel. Agent code must not use channels")
		return
	}
	c.report(n, "SUB005", "range over %s is not statically bounded. Range over a slice, map, string or array", c.ts(t))
}

func (c *checker) subsetCall(n *ast.CallExpr) {
	if id, ok := unparen(n.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "panic":
				c.report(n, "SUB003", "panic() crashes the workflow. Return a wf.Failed-style effect or an error value instead")
			case "close":
				c.report(n, "SUB002", "close() is a channel operation. Agent code must not use channels")
			}
		}
	}
}

func isIntegerType(t types.Type) bool {
	if t == nil {
		return false
	}
	if _, ok := t.(*types.TypeParam); ok {
		return true // conservative: may be instantiated with an integer
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

func (c *checker) division(at ast.Node, x, y ast.Expr, op string) {
	if !isIntegerType(c.info.TypeOf(x)) {
		return
	}
	if tv, ok := c.info.Types[y]; ok && tv.Value != nil && constant.Sign(tv.Value) != 0 {
		return // divisor is a non-zero constant: total
	}
	c.report(at, "SUB003", "integer %q panics when the divisor is zero. Use a total helper (e.g. one that takes a default for a zero divisor)", op)
}

// recursion reports direct self-calls (including method self-calls). Mutual
// recursion and recursion through function values are not detected.
func (c *checker) recursion(fd *ast.FuncDecl) {
	if fd.Body == nil {
		return
	}
	self, _ := c.info.Defs[fd.Name].(*types.Func)
	if self == nil {
		return
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if fn := c.callee(call.Fun); fn != nil && fn.Origin() == self.Origin() {
				c.report(call, "SUB005", "%s calls itself; recursion has no static bound. Rewrite with `for range` or a Fold combinator", fd.Name.Name)
			}
		}
		return true
	})
}

// subsetSelector handles package-qualified uses: phi.New (PHI005) and
// functions/vars/consts of types-only packages (SUB004).
func (c *checker) subsetSelector(n *ast.SelectorExpr) {
	x, ok := n.X.(*ast.Ident)
	if !ok {
		return
	}
	pn, ok := c.info.Uses[x].(*types.PkgName)
	if !ok {
		return
	}
	path := pn.Imported().Path()
	obj := c.info.Uses[n.Sel]
	if path == phiPath {
		if obj != nil && obj.Name() == "New" {
			if !mayConstructPHI(c.pkg.Path()) {
				c.report(n, "PHI005", "phi.New constructs PHI outside an ingestion adapter. Take the Sensitive value from the Event; only goop/ingest and goop/trusted may call it")
			}
			return
		}
		if restricted[n.Sel.Name] {
			return // already PHI003
		}
	}
	if typesOnly, listed := allowedImports[path]; listed && typesOnly {
		_, isType := obj.(*types.TypeName)
		_, isConst := obj.(*types.Const)
		// time constants (time.Hour) are pure values; time.Now, Sleep etc. are not.
		if obj != nil && !isType && !(path == "time" && isConst) {
			c.report(n, "SUB004", "%s.%s is not a type; package %s may be used for types only. Get the value from the Event or State instead", pn.Name(), n.Sel.Name, path)
		}
	}
}
