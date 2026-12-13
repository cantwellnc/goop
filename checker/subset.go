package checker

// Restricted-subset rules for agent-written Temporal workflow packages
// (goop/agent/...). Activities live outside goop/agent and may do I/O.
//
//   SUB001 no package-level vars (except blank `_`), no init()
//   SUB002 no go statements, channel types/ops/select, or sync / sync/atomic imports
//   SUB003 no panic(), no unchecked x.(T) (comma-ok and type switches are fine),
//          no integer / or % unless the divisor is a non-zero constant
//   SUB004 imports limited to an allowlist; phi and time may be used for types only
//   SUB005 no direct recursion; no `for` loops except `for range` over slice/array/string
//   SUB006 no range over a map (random order breaks replay); use comb.Entries

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strconv"
	"strings"
)

func init() {
	trusted["trusted/comb"] = true
	extraRules = append(extraRules, func(c *checker, path string, files []*ast.File) {
		if strings.HasPrefix(path, c.module+"/agent/") {
			c.subset(files)
		}
	})
}

// allowedImports maps import path -> true when only types may be used from it.
var allowedImports = map[string]bool{
	"go.temporal.io/sdk/workflow": false,
	"go.temporal.io/sdk/temporal": false,
	"strings":                     false,
	"strconv":                     false,
	"sort":                        false,
	"math":                        false,
	"unicode":                     false,
	"time":                        true,
}

// importRule reports whether p may be imported, and whether only for its types.
func (c *checker) importRule(p string) (typesOnly, listed bool) {
	switch p {
	case c.module + "/trusted/comb":
		return false, true
	case c.phi:
		return true, true
	}
	typesOnly, listed = allowedImports[p]
	return typesOnly, listed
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
			c.report(imp, "SUB002", "import %q brings shared-memory concurrency. Use workflow.Go and workflow.Channel", p)
		case bannedImports[p]: // already PHI004
		default:
			if _, ok := c.importRule(p); !ok {
				c.report(imp, "SUB004", "import %q is not on the agent allowlist (temporal workflow and temporal, comb, phi types, strings, strconv, sort, math, unicode, time types). Do I/O in an activity", p)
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
							c.report(id, "SUB001", "package-level var %s is mutable global state. Use a const, or pass it as an argument", id.Name)
						}
					}
				}
			}
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				c.report(d.Name, "SUB001", "init() runs implicit code at load time. Delete it and initialise inside the workflow")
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
			c.report(n, "SUB002", "go statement starts a native goroutine, which breaks replay. Use workflow.Go")
		case *ast.SelectStmt:
			c.report(n, "SUB002", "native select breaks replay. Use workflow.NewSelector")
		case *ast.ChanType:
			c.report(n, "SUB002", "native channel type. Use workflow.Channel")
		case *ast.SendStmt:
			c.report(n, "SUB002", "native channel send. Use workflow.Channel")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				c.report(n, "SUB002", "native channel receive. Use workflow.Channel")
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
	case *types.Map:
		c.report(n, "SUB006", "range over a map: iteration order is random, so the workflow history would differ between a run and its replay. Iterate comb.Entries(m), which is sorted by key")
		return
	case *types.Slice, *types.Array:
		return
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return
		}
	case *types.Chan:
		c.report(n, "SUB002", "range over a native channel. Use workflow.Channel")
		return
	}
	c.report(n, "SUB005", "range over %s is not statically bounded. Range over a slice, map, string or array", c.ts(t))
}

func (c *checker) subsetCall(n *ast.CallExpr) {
	if id, ok := unparen(n.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			switch b.Name() {
			case "panic":
				c.report(n, "SUB003", "panic() crashes the workflow. Return an error instead")
			case "close":
				c.report(n, "SUB002", "close() is a native channel operation. Use workflow.Channel")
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
	c.report(at, "SUB003", "integer %q panics when the divisor is zero. Use comb.Div / comb.Mod, which return an Option for a zero divisor", op)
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
	if path == c.phi {
		if restricted[n.Sel.Name] || ingestOnly[n.Sel.Name] {
			return // already PHI003 / PHI005
		}
	}
	if typesOnly, listed := c.importRule(path); listed && typesOnly {
		_, isType := obj.(*types.TypeName)
		_, isConst := obj.(*types.Const)
		// time constants (time.Hour) are pure values; time.Now, Sleep etc. are not.
		if obj != nil && !isType && !(path == "time" && isConst) {
			c.report(n, "SUB004", "%s.%s is not a type; package %s may be used for types only. Use the workflow package (workflow.Now, workflow.Sleep) instead", pn.Name(), n.Sel.Name, path)
		}
	}
}
