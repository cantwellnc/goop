package checker

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// trusted lists the packages, relative to the analyzed module, that may receive
// PHI and are not checked. Optional rule sets add to it from init().
var trusted = map[string]bool{"trusted/phi": true, "trusted/sinklib": true}

// extraRules run after the PHI rules on each package's non-test files. Optional
// rule sets register here from init(), so adding one does not edit this file.
var extraRules []func(c *checker, path string, files []*ast.File)
var restricted = map[string]bool{"Reveal": true, "Concretize": true, "Admits": true}

// ingestOnly: phi constructors that mint a Sensitive with a caller-chosen policy.
var ingestOnly = map[string]bool{"New": true, "AllowOnly": true}

var bannedImports = map[string]bool{"reflect": true, "unsafe": true, "plugin": true, "C": true}

type checker struct {
	config // module-derived package paths
	fset   *token.FileSet
	pkg    *types.Package
	info   *types.Info
	path   string // import path of the package under test, without a "_test" suffix
	diags  []analysis.Diagnostic
}

// inIngest reports whether the package at path may mint Sensitive values and read raw
// input: it is one of the -ingest paths or below one. Every rule that exempts
// ingestion code uses this, so they agree on the scope.
func (c *checker) inIngest(path string) bool {
	for _, p := range c.ingest {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

// check runs the PHI rules and then the extra rules over one type-checked package.
// path is the import path of the package under test (without any "_test" suffix).
func (c *checker) check(path string, files []*ast.File) {
	c.path = path
	var srcFiles []*ast.File
	for _, f := range files {
		c.file(f)
		if !c.isTestFile(f.Pos()) {
			srcFiles = append(srcFiles, f)
		}
	}
	for _, rule := range extraRules {
		rule(c, path, srcFiles)
	}
}

// isTestFile looks at the real file name: a //line directive must not be able to
// pass production code off as a test.
func (c *checker) isTestFile(pos token.Pos) bool {
	return strings.HasSuffix(c.fset.PositionFor(pos, false).Filename, "_test.go")
}

func (c *checker) report(n ast.Node, code, format string, args ...any) {
	c.diags = append(c.diags, analysis.Diagnostic{Pos: n.Pos(), Category: code, Message: code + " " + fmt.Sprintf(format, args...)})
}

func (c *checker) ts(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

func (c *checker) file(f *ast.File) {
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); bannedImports[p] {
			c.report(imp, "PHI004", "import %q can bypass type-based encapsulation; only trusted packages may use it. Remove the import; code that needs it belongs in a trusted package with a human owner", p)
		}
	}
	var stack []ast.Node
	ast.Inspect(f, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch n := n.(type) {
		case *ast.Ident:
			c.restrictedUse(n, stack)
		case *ast.CallExpr:
			c.call(n)
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i := range n.Lhs {
					if lt := c.info.TypeOf(n.Lhs[i]); lt != nil {
						c.erasure(n.Rhs[i], lt, "assignment")
					}
				}
			} else if tup := tupleOf(c.info, n.Rhs); tup != nil && tup.Len() == len(n.Lhs) {
				for i := range n.Lhs {
					if lt := c.info.TypeOf(n.Lhs[i]); lt != nil {
						c.erasureT(n.Rhs[0], tup.At(i).Type(), lt, "assignment")
					}
				}
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				for _, v := range n.Values {
					c.erasure(v, c.info.TypeOf(n.Type), "variable declaration")
				}
				if tup := tupleOf(c.info, n.Values); tup != nil {
					for i := 0; i < tup.Len(); i++ {
						c.erasureT(n.Values[0], tup.At(i).Type(), c.info.TypeOf(n.Type), "variable declaration")
					}
				}
			} else if tup := tupleOf(c.info, n.Values); tup != nil && tup.Len() == len(n.Names) {
				// untyped: destinations take the tuple types exactly, nothing to erase
			}
		case *ast.ReturnStmt:
			if sig := enclosingSig(stack, c.info); sig != nil {
				if sig.Results().Len() == len(n.Results) {
					for i, r := range n.Results {
						c.erasure(r, sig.Results().At(i).Type(), "return")
					}
				} else if tup := tupleOf(c.info, n.Results); tup != nil && tup.Len() == sig.Results().Len() {
					for i := 0; i < tup.Len(); i++ {
						c.erasureT(n.Results[0], tup.At(i).Type(), sig.Results().At(i).Type(), "return")
					}
				}
			}
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				kt, vt := rangeTypes(c.info.TypeOf(n.X))
				if n.Key != nil && kt != nil {
					if lt := c.info.TypeOf(n.Key); lt != nil {
						c.erasureT(n.X, kt, lt, "range assignment")
					}
				}
				if n.Value != nil && vt != nil {
					if lt := c.info.TypeOf(n.Value); lt != nil {
						c.erasureT(n.X, vt, lt, "range assignment")
					}
				}
			}
		case *ast.SendStmt:
			if ch, ok := c.info.TypeOf(n.Chan).Underlying().(*types.Chan); ok {
				c.erasure(n.Value, ch.Elem(), "channel send")
			}
		case *ast.CompositeLit:
			c.composite(n)
		case *ast.TypeAssertExpr:
			if n.Type != nil {
				c.assertion(n.X, n.Type)
			}
		case *ast.TypeSwitchStmt:
			var x ast.Expr
			switch a := n.Assign.(type) {
			case *ast.ExprStmt:
				x = a.X
			case *ast.AssignStmt:
				if len(a.Rhs) == 1 {
					x = a.Rhs[0]
				}
			}
			if ta, ok := unparen(x).(*ast.TypeAssertExpr); ok {
				for _, cl := range n.Body.List {
					for _, t := range cl.(*ast.CaseClause).List {
						c.assertion(ta.X, t)
					}
				}
			}
		}
		return true
	})
}

// assertion checks x.(T) and `case T` of a type switch on x. Asserting a PHI-bearing
// interface (one whose methods carry PHI, see holdsPHI) to an interface that is not
// PHI-bearing, such as fmt.Stringer or any, would hide the PHI again.
func (c *checker) assertion(x, typ ast.Expr) {
	t, st := c.info.TypeOf(typ), c.info.TypeOf(x)
	if t == nil || st == nil || !types.IsInterface(t) || c.containsPHI(t) || !c.containsPHI(st) {
		return
	}
	c.report(typ, "PHI002", "type assertion from %s (may hold PHI) to %s hides the PHI from every later check. Assert to the concrete type instead", c.ts(st), c.ts(t))
}

// tupleOf returns the result tuple when exprs is a single multi-value call.
func tupleOf(info *types.Info, exprs []ast.Expr) *types.Tuple {
	if len(exprs) != 1 {
		return nil
	}
	t, _ := info.TypeOf(exprs[0]).(*types.Tuple)
	if t == nil || t.Len() < 2 {
		return nil
	}
	return t
}

func rangeTypes(t types.Type) (k, v types.Type) {
	if t == nil {
		return nil, nil
	}
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return types.Typ[types.Int], u.Elem()
	case *types.Array:
		return types.Typ[types.Int], u.Elem()
	case *types.Pointer:
		if a, ok := u.Elem().Underlying().(*types.Array); ok {
			return types.Typ[types.Int], a.Elem()
		}
	case *types.Map:
		return u.Key(), u.Elem()
	case *types.Chan:
		return u.Elem(), nil
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return types.Typ[types.Int], types.Typ[types.Rune]
		}
	}
	return nil, nil
}

// restrictedUse reports references to restricted functions under any spelling.
func (c *checker) restrictedUse(id *ast.Ident, stack []ast.Node) {
	c.genericInstance(id)
	c.foreignValue(id, stack)
	fn, ok := c.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil {
		return
	}
	if sig, _ := fn.Type().(*types.Signature); sig != nil && sig.Recv() != nil {
		return
	}
	if rel, ok := strings.CutPrefix(fn.Pkg().Path(), c.module+"/"); ok {
		if why, ok := startupOnly[rel+"."+fn.Name()]; ok {
			c.startupUse(id, stack, fn, why)
			return
		}
	}
	if fn.Pkg().Path() != c.phi || !(restricted[fn.Name()] || ingestOnly[fn.Name()]) {
		return
	}
	var node ast.Node = id
	if len(stack) >= 2 {
		if sel, ok := stack[len(stack)-2].(*ast.SelectorExpr); ok && sel.Sel == id {
			node = sel
		}
	}
	if restricted[fn.Name()] {
		c.report(node, "PHI003", "phi.%s lets PHI leave its policy container; only trusted packages (sinklib) may call it. Pass the Sensitive value to a sink instead: sinklib.Log with sinklib.PHI, sinklib.WriteJSON with JSONPHI, sinklib.WriteHTML with HTMLPHIRow, sinklib.OnDB(db).Exec with ArgPHI, or sinklib.Clinician", fn.Name())
		return
	}
	if c.isTestFile(node.Pos()) {
		return // tests may build fixtures; production code may not
	}
	if c.inIngest(c.path) {
		return
	}
	c.report(node, "PHI005", "phi.%s mints a Sensitive value with a caller-chosen policy; only packages at or below %s, and trusted packages, may call it. Move the code that builds this value into an ingest package, or take the Sensitive value from an ingestion adapter (ingest/fhir, ingest/sqlrow)", fn.Name(), strings.Join(c.ingest, ", "))
}

// startupOnly are functions outside phi that only start-up code may call, keyed by
// module-relative package path and name. They choose where trusted sinks send data.
var startupOnly = map[string]string{
	"trusted/sinklib.SetClinicianUI":    "it chooses where clinician-visible PHI is written, and the destination receives cleartext",
	"trusted/sinklib.SetLogDestination": "it chooses where log lines go, and a line can hold PHI that a policy admits to the log sink",
}

// startupPrefixes are the module-relative directories whose packages (and test
// files anywhere) may call startupOnly functions. Give them human owners in CODEOWNERS.
var startupPrefixes = []string{"cmd/", "services/"}

func (c *checker) startupUse(id *ast.Ident, stack []ast.Node, fn *types.Func, why string) {
	var node ast.Node = id
	if len(stack) >= 2 {
		if sel, ok := stack[len(stack)-2].(*ast.SelectorExpr); ok && sel.Sel == id {
			node = sel
		}
	}
	if c.isTestFile(node.Pos()) {
		return
	}
	rel := strings.TrimPrefix(c.pkg.Path(), c.module+"/")
	for _, p := range startupPrefixes {
		if strings.HasPrefix(rel, p) {
			return
		}
	}
	c.report(node, "PHI003", "%s may only be called from start-up code under %s (%s)", fn.Name(), strings.Join(startupPrefixes, " or "), why)
}

// foreign reports whether pkg is outside the code this run checks and is not trusted.
func (c *checker) foreign(pkg *types.Package) bool {
	return pkg != nil && !c.local(pkg.Path()) && !c.trusted[pkg.Path()]
}

// foreignValue reports a function or variable from a foreign package used as a value
// when its type carries PHI. Calls through function values and module-local
// interfaces are allowed because every function such a value can hold is checked
// code (see call); this rule closes the one other source, unchecked code: a generic
// function instantiated with a PHI type (f := ext.Print[Patient]), or a package outside
// the module that names the module's PHI types. Direct calls are checked by call.
func (c *checker) foreignValue(id *ast.Ident, stack []ast.Node) {
	obj := c.info.Uses[id]
	switch o := obj.(type) {
	case *types.Func:
		if pureStd(o) {
			return
		}
	case *types.Var:
	default:
		return
	}
	if !c.foreign(obj.Pkg()) {
		return
	}
	var node ast.Expr = id
	i := len(stack) - 2
	if i >= 0 {
		if sel, ok := stack[i].(*ast.SelectorExpr); ok && sel.Sel == id {
			node, i = sel, i-1
		}
	}
	for i >= 0 { // f[T](x) is a direct call too
		if ix, ok := stack[i].(*ast.IndexExpr); ok && ix.X == node {
			node, i = ix, i-1
		} else if ix, ok := stack[i].(*ast.IndexListExpr); ok && ix.X == node {
			node, i = ix, i-1
		} else {
			break
		}
	}
	if i >= 0 {
		if call, ok := stack[i].(*ast.CallExpr); ok && unparen(call.Fun) == node {
			return // call checks the arguments (foreignFuncExpr for variables) and results
		}
	}
	t := c.info.TypeOf(node)
	if t == nil || !(c.containsPHI(t) || c.sigMayHide(t)) {
		return
	}
	c.report(node, "PHI001", "%s from %s, which this run does not check, has the PHI-bearing type %s; through it PHI reaches unchecked code. Do not take it as a value: call it directly, or write the PHI-handling function in this module", types.ExprString(node), obj.Pkg().Path(), c.ts(t))
}

// sigMayHide reports a function type whose parameters or results may carry PHI through
// a type parameter.
func (c *checker) sigMayHide(t types.Type) bool {
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return false
	}
	for _, tup := range []*types.Tuple{sig.Params(), sig.Results()} {
		for i := 0; i < tup.Len(); i++ {
			if mayHideInTypeParam(tup.At(i).Type(), map[types.Type]bool{}) {
				return true
			}
		}
	}
	return false
}

// foreignFuncExpr reports a callee expression that reads a function-typed variable or
// field declared in a foreign package (ext.Hook(p)); such a value may hold any function.
func (c *checker) foreignFuncExpr(e ast.Expr) bool {
	var id *ast.Ident
	switch f := unparen(e).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return false
	}
	v, ok := c.info.Uses[id].(*types.Var)
	return ok && c.foreign(v.Pkg())
}

func enclosingSig(stack []ast.Node, info *types.Info) *types.Signature {
	for i := len(stack) - 1; i >= 0; i-- {
		switch f := stack[i].(type) {
		case *ast.FuncDecl:
			if o := info.Defs[f.Name]; o != nil {
				s, _ := o.Type().(*types.Signature)
				return s
			}
		case *ast.FuncLit:
			s, _ := info.TypeOf(f).(*types.Signature)
			return s
		}
	}
	return nil
}

func (c *checker) composite(n *ast.CompositeLit) {
	t := c.info.TypeOf(n)
	if t == nil {
		return
	}
	switch u := t.Underlying().(type) {
	case *types.Slice, *types.Array:
		var elem types.Type
		if s, ok := u.(*types.Slice); ok {
			elem = s.Elem()
		} else {
			elem = u.(*types.Array).Elem()
		}
		for _, e := range n.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				e = kv.Value
			}
			c.erasure(e, elem, "composite literal")
		}
	case *types.Map:
		for _, e := range n.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				c.erasure(kv.Key, u.Key(), "composite literal")
				c.erasure(kv.Value, u.Elem(), "composite literal")
			}
		}
	case *types.Struct:
		for i, e := range n.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if id, ok := kv.Key.(*ast.Ident); ok {
					for j := 0; j < u.NumFields(); j++ {
						if u.Field(j).Name() == id.Name {
							c.erasure(kv.Value, u.Field(j).Type(), "composite literal")
						}
					}
				}
			} else if i < u.NumFields() {
				c.erasure(e, u.Field(i).Type(), "composite literal")
			}
		}
	}
}

// erasureHint says how to avoid converting a PHI-bearing value to dst.
func (c *checker) erasureHint(dst types.Type) string {
	if types.Identical(dst, types.Universe.Lookup("error").Type()) {
		return "Code that receives an error can print it with %+v or read its fields by reflection (json, structured loggers). Keep only a non-PHI key (an ID or pseudonym) in the error type"
	}
	if n, ok := types.Unalias(dst).(*types.Named); ok && n.Obj().Pkg() != nil && c.local(n.Obj().Pkg().Path()) {
		return fmt.Sprintf("Keep the concrete type, or give %s a method that takes or returns the PHI type: an interface of this module whose methods carry PHI is tracked as PHI, so converting to it erases nothing", n.Obj().Name())
	}
	if it, ok := dst.Underlying().(*types.Interface); ok && it.Empty() {
		return "Keep the concrete type: use a typed variable, field, slice, map or channel instead of any"
	}
	return "Keep the concrete type; the interface is declared outside this module, so its implementations are not all checked"
}

// foreignImpl reports converting src to a PHI-bearing interface when a method that
// implements it is declared in a foreign package (embedded, or src is foreign).
func (c *checker) foreignImpl(e ast.Expr, src, dst types.Type) {
	it, ok := dst.Underlying().(*types.Interface)
	if !ok || types.IsInterface(src) {
		return // interface to interface: src's implementations were checked when converted
	}
	for i := 0; i < it.NumMethods(); i++ {
		m := it.Method(i)
		obj, _, _ := types.LookupFieldOrMethod(src, true, m.Pkg(), m.Name())
		if f, ok := obj.(*types.Func); ok && c.foreign(f.Pkg()) {
			c.report(e, "PHI002", "%s implements %s with method %s from %s, which this run does not check, and the interface carries PHI. Implement the method in this module", c.ts(src), c.ts(dst), m.Name(), f.Pkg().Path())
			return
		}
	}
}

func (c *checker) erasure(e ast.Expr, dst types.Type, what string) {
	c.erasureT(e, c.info.TypeOf(e), dst, what)
}

func (c *checker) erasureT(e ast.Expr, st, dst types.Type, what string) {
	if dst == nil || !types.IsInterface(dst) || c.sealedTrusted(dst) {
		return
	}
	if st == nil {
		return
	}
	if c.containsPHI(dst) {
		// The interface's own methods carry PHI, so holdsPHI tracks every value of it
		// as PHI and nothing is erased. Its methods may be called with PHI (see call),
		// which is sound only while every implementation is checked code.
		c.foreignImpl(e, st, dst)
		return
	}
	if c.containsPHI(st) {
		c.report(e, "PHI002", "%s converts %s (%s) to %s, erasing the PHI type so no later check can see it. %s", what, c.ts(st), c.carries(st), c.ts(dst), c.erasureHint(dst))
		return
	}
	// Assigning to a type parameter keeps the value typed; any other interface hides it.
	if _, ok := types.Unalias(dst).(*types.TypeParam); !ok && mayHideInTypeParam(st, map[types.Type]bool{}) {
		c.report(e, "PHI002", "%s converts %s to %s: its type parameter may carry PHI, and no later check can see it. Keep the concrete type", what, c.ts(st), c.ts(dst))
	}
}

// mayHideInTypeParam reports whether a value of type t can hold PHI that the
// type shape does not show, because part of t is a type parameter.
func mayHideInTypeParam(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	any_ := func(ts ...types.Type) bool {
		for _, x := range ts {
			if mayHideInTypeParam(x, seen) {
				return true
			}
		}
		return false
	}
	switch t := t.(type) {
	case *types.Alias:
		return any_(types.Unalias(t))
	case *types.TypeParam:
		return !onlyBasic(t.Constraint())
	case *types.Named:
		for i := 0; i < t.TypeArgs().Len(); i++ {
			if any_(t.TypeArgs().At(i)) {
				return true
			}
		}
		return any_(t.Underlying()) // a local type declared inside a generic body
	case *types.Pointer:
		return any_(t.Elem())
	case *types.Slice:
		return any_(t.Elem())
	case *types.Array:
		return any_(t.Elem())
	case *types.Chan:
		return any_(t.Elem())
	case *types.Map:
		return any_(t.Key(), t.Elem())
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if any_(t.Field(i).Type()) {
				return true
			}
		}
	}
	return false
}

// onlyBasic reports whether a constraint admits only basic types (cmp.Ordered,
// ~int | ~string), none of which can hold phi.Sensitive.
func onlyBasic(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return true
	case *types.Union:
		for i := 0; i < u.Len(); i++ {
			if !onlyBasic(u.Term(i).Type()) {
				return false
			}
		}
		return u.Len() > 0
	case *types.Interface:
		// Embedded constraints intersect, so one basic-only embed is enough.
		for i := 0; i < u.NumEmbeddeds(); i++ {
			if onlyBasic(u.EmbeddedType(i)) {
				return true
			}
		}
	}
	return false
}

func unparen(e ast.Expr) ast.Expr {
	for {
		p, ok := e.(*ast.ParenExpr)
		if !ok {
			return e
		}
		e = p.X
	}
}

func (c *checker) callee(fun ast.Expr) *types.Func {
	switch f := unparen(fun).(type) {
	case *ast.Ident:
		fn, _ := c.info.Uses[f].(*types.Func)
		return fn
	case *ast.SelectorExpr:
		fn, _ := c.info.Uses[f.Sel].(*types.Func)
		return fn
	case *ast.IndexExpr:
		return c.callee(f.X)
	case *ast.IndexListExpr:
		return c.callee(f.X)
	}
	return nil
}

func paramType(sig *types.Signature, i int, ellipsis bool) types.Type {
	n := sig.Params().Len()
	if sig.Variadic() && i >= n-1 {
		last := sig.Params().At(n - 1).Type().(*types.Slice)
		if ellipsis {
			return last
		}
		return last.Elem()
	}
	if i < n {
		return sig.Params().At(i).Type()
	}
	return nil
}

func (c *checker) call(n *ast.CallExpr) {
	if tv, ok := c.info.Types[n.Fun]; ok && tv.IsType() { // conversion
		if len(n.Args) == 1 {
			c.erasure(n.Args[0], tv.Type, "conversion")
		}
		return
	}
	if id, ok := unparen(n.Fun).(*ast.Ident); ok {
		if b, ok := c.info.Uses[id].(*types.Builtin); ok {
			if b.Name() == "append" && len(n.Args) > 1 && !n.Ellipsis.IsValid() {
				if sl, ok := c.info.TypeOf(n.Args[0]).Underlying().(*types.Slice); ok {
					for _, a := range n.Args[1:] {
						c.erasure(a, sl.Elem(), "append")
					}
				}
			}
			if b.Name() == "panic" || b.Name() == "print" || b.Name() == "println" {
				for _, a := range n.Args {
					if t := c.info.TypeOf(a); t != nil && c.containsPHI(t) {
						c.report(a, "PHI001", "builtin %s would print PHI-bearing %s", b.Name(), c.ts(t))
					}
				}
			}
			return
		}
	}
	sig, _ := c.info.TypeOf(n.Fun).Underlying().(*types.Signature)
	if sig == nil {
		return
	}
	fn := c.callee(n.Fun)
	_, isLit := unparen(n.Fun).(*ast.FuncLit)
	name, pkgPath, dynamic := "(function value)", "", true
	if fn != nil {
		name = fn.FullName()
		if fn.Pkg() != nil {
			pkgPath = fn.Pkg().Path()
		}
		// Read the receiver from the method, not from n.Fun's signature:
		// go/types strips it from a selector expression.
		fsig, _ := fn.Type().(*types.Signature)
		dynamic = fsig != nil && fsig.Recv() != nil && types.IsInterface(fsig.Recv().Type())
		if dynamic {
			name = "interface method " + fn.Name()
		}
	}
	psig := sig // declared (uninstantiated) signature, so type parameters count as erasure
	if fn != nil {
		if s, ok := fn.Origin().Type().(*types.Signature); ok {
			psig = s
		}
	}
	// checkedCallee: every function the call can reach is checked code, so PHI may be
	// passed to it like to a function of this module. A function value can only hold a
	// closure, a function or method of this module, a trusted one, or a foreign one;
	// foreign ones are reported where they become values (foreignValue, foreignFuncExpr).
	// An interface method declared in this module can only be implemented by checked
	// code once foreignImpl has vetted every conversion to it. Packages outside the
	// module that import the module's own PHI types are not covered (README, Limits).
	iface := fn != nil && dynamic
	checkedCallee := (fn == nil && !isLit && !c.foreignFuncExpr(n.Fun)) || (iface && c.local(pkgPath))
	// keepsType: the parameter keeps the PHI type visible inside the callee.
	keepsType := func(pt types.Type) bool {
		if pt == nil {
			return iface // the receiver of an interface method
		}
		if _, ok := types.Unalias(pt).(*types.TypeParam); ok {
			return false
		}
		return !types.IsInterface(pt) || c.containsPHI(pt)
	}
	before := len(c.diags)
	check := func(e ast.Expr, t types.Type, pt types.Type) {
		if t == nil {
			return
		}
		// tp: no PHI is visible in t, but a type parameter in it may stand for PHI.
		tp := !c.containsPHI(t)
		if tp && !mayHideInTypeParam(t, map[types.Type]bool{}) {
			return
		}
		if tp && c.trusted[pkgPath] {
			return
		}
		switch {
		case isLit:
			c.erasureT(e, t, pt, "call")
		case tp && (fn == nil || dynamic || c.local(pkgPath)):
			c.erasureT(e, t, pt, "call")
		case (fn == nil || dynamic) && checkedCallee && keepsType(pt):
			if pt != nil {
				c.erasureT(e, t, pt, "call") // vets implementations of a PHI-bearing interface
			}
		case iface && !checkedCallee:
			c.report(e, "PHI001", "%s (%s) passed to %s of %s, which is declared in %s outside this module, so its implementations are not all checked. Call the concrete type, or declare an interface in this module", c.ts(t), c.carries(t), name, c.ts(recvOf(fn)), pkgPath)
		case fn == nil && !checkedCallee:
			c.report(e, "PHI001", "%s (%s) passed to %s, a function-typed variable of a package this run does not check, so it may hold any function. Call a function of this module instead", c.ts(t), c.carries(t), types.ExprString(n.Fun))
		case fn == nil || dynamic:
			c.report(e, "PHI001", "%s (%s) passed to %s as %s, which hides the PHI type, and the callee may be any function of its type (such as fmt.Println). Give the parameter the concrete PHI type, or call a sinklib sink", c.ts(t), c.carries(t), name, c.ts(pt))
		case pureStd(fn):
		case c.trusted[pkgPath]:
		case c.local(pkgPath):
			c.erasureT(e, t, pt, "call to "+name)
		case tp:
			if pt != nil && types.IsInterface(pt) {
				c.report(e, "PHI001", "%s (type parameter, may carry PHI) passed to untrusted %s. Keep PHI-typed values out of generic code that prints", c.ts(t), name)
			}
		default:
			c.report(e, "PHI001", "%s (%s) passed to untrusted %s. %s", c.ts(t), c.carries(t), name, sinkHint(fn))
		}
	}
	defer func() {
		// A foreign function that returns PHI-bearing values (ext.Make[Patient]() returning
		// a func(Patient)) hands this code values built by unchecked code.
		if len(c.diags) > before || fn == nil || dynamic || pureStd(fn) || !c.foreign(fn.Pkg()) {
			return
		}
		if rt := sig.Results(); rt.Len() > 0 && (c.containsPHI(rt) || c.sigMayHide(sig)) {
			c.report(n, "PHI001", "%s, which this run does not check, returns PHI-bearing %s. Build the value in this module or in an ingest package", name, c.ts(rt))
		}
	}()
	if sel, ok := unparen(n.Fun).(*ast.SelectorExpr); ok {
		if s := c.info.Selections[sel]; s != nil {
			switch s.Kind() {
			case types.MethodVal:
				check(sel.X, receiverType(s), nil)
			case types.MethodExpr:
				psig = sig // receiver is the first parameter
			}
		}
	}
	if tup := tupleOf(c.info, n.Args); tup != nil {
		for j := 0; j < tup.Len(); j++ {
			check(n.Args[0], tup.At(j).Type(), paramType(psig, j, n.Ellipsis.IsValid()))
		}
		return
	}
	for i, a := range n.Args {
		check(a, c.info.TypeOf(a), paramType(psig, i, n.Ellipsis.IsValid()))
	}
}

func recvOf(fn *types.Func) types.Type {
	if sig, ok := fn.Type().(*types.Signature); ok && sig.Recv() != nil {
		return sig.Recv().Type()
	}
	return types.Typ[types.Invalid]
}

// sinkHint says which trusted sink replaces a call to fn.
func sinkHint(fn *types.Func) string {
	pkg := ""
	if fn.Pkg() != nil {
		pkg = fn.Pkg().Path()
	}
	switch {
	case pkg == "context" && fn.Name() == "WithValue":
		return "A context value is stored as any, and any code holding the context can read it back and print it. Pass the value as a typed parameter, or put a non-PHI key (an ID) in the context and look the value up"
	case pkg == "sync" || pkg == "sync/atomic":
		return "It stores the value as any, which hides the PHI type from every later check. Use a typed container instead, such as a map[K]V guarded by a sync.Mutex"
	case pkg == "net/http" && (fn.Name() == "Handle" || fn.Name() == "Serve" || fn.Name() == "ServeTLS"):
		return "net/http keeps the handler as an http.Handler, an interface it may format or inspect. Register a method value instead (mux.HandleFunc(pattern, s.ServeHTTP)): a func carries no PHI-bearing type"
	case pkg == "net/http":
		return "Write responses with sinklib.WriteJSON (sinklib.JSONPHI for PHI fields) or sinklib.WriteHTML (sinklib.HTMLPHIRow)"
	case pkg == "fmt" && (fn.Name() == "Errorf" || strings.HasPrefix(fn.Name(), "Sprint")), pkg == "errors":
		return "Strings and errors built from PHI are plain and reach logs and responses unchecked. Use a non-PHI key (an ID or pseudonym), or send the value to a sinklib sink"
	case pkg == "fmt", pkg == "log", pkg == "log/slog", pkg == "os", pkg == "io", pkg == "bufio":
		return "Log through sinklib.Log with sinklib.Str for plain fields and sinklib.PHI for Sensitive ones (the policy decides what is written), or log a non-PHI key"
	case pkg == "encoding/json", pkg == "encoding/xml", pkg == "encoding/gob":
		return "Write JSON responses with sinklib.WriteJSON and sinklib.JSONPHI. Decode raw input in an ingest package into plain wire structs, then wrap"
	case pkg == "html/template", pkg == "text/template":
		return "Render with sinklib.WriteHTML (sinklib.HTMLPHIRow, sinklib.HTMLPHIText)"
	case pkg == "database/sql" && fn.Name() == "Scan":
		return "Read PHI columns with ingest/sqlrow (sqlrow.Query with sqlrow.PHIString), which wraps each value with its policy"
	case pkg == "testing":
		return "Tests are checked too: print a non-PHI field (an ID, a stage) or compare fields instead of printing the value"
	case pkg == "database/sql", strings.HasPrefix(pkg, "database/sql/"):
		return "Write with sinklib.OnDB(db).Exec(ctx, query, sinklib.ArgPHI(v), ...) and read with ingest/sqlrow (sqlrow.Query, sqlrow.PHIString)"
	}
	return "PHI may only leave through trusted/sinklib (Log, WriteJSON, WriteHTML, OnDB(db).Exec, Clinician). Pass a non-PHI field instead, or move the code that needs the raw value into an ingest package"
}

// receiverType is the type a method is really called on. For a method promoted from
// an embedded field that is the field's type, not the outer struct's: calling Lock on
// a struct that embeds a mutex hands the mutex to Lock, not the struct.
func receiverType(s *types.Selection) types.Type {
	t := s.Recv()
	idx := s.Index()
	for _, i := range idx[:len(idx)-1] {
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok || i >= st.NumFields() {
			return s.Recv()
		}
		t = st.Field(i).Type()
	}
	return t
}

// pureStd reports standard-library functions that neither keep nor emit their arguments:
// they reorder, copy or lock. Functions that store a value as `any` (sync.Map, sync.Pool,
// context.WithValue) are not here.
func pureStd(fn *types.Func) bool {
	if fn == nil || fn.Pkg() == nil {
		return false
	}
	switch fn.Pkg().Path() {
	case "slices", "maps", "cmp", "sort":
		return true
	case "encoding/json", "encoding/xml":
		// Decoding writes into its destination and never outputs it; its errors name
		// types and offsets, not values. Methods it calls on the destination
		// (UnmarshalJSON) belong to the destination's type and are checked there.
		if fn.Name() == "Unmarshal" {
			return true
		}
		sig, _ := fn.Type().(*types.Signature)
		return fn.Name() == "Decode" && sig != nil && sig.Recv() != nil
	case "sync":
		sig, _ := fn.Type().(*types.Signature)
		if sig == nil || sig.Recv() == nil {
			return false
		}
		t := sig.Recv().Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			switch n.Obj().Name() {
			case "Mutex", "RWMutex", "WaitGroup", "Once":
				return true
			}
		}
	}
	return false
}

// carries says how t holds PHI, for messages.
func (c *checker) carries(t types.Type) string {
	if types.IsInterface(t) && !c.sealedTrusted(t) {
		return "its methods take or return PHI"
	}
	return "contains phi.Sensitive"
}

func (c *checker) containsPHI(t types.Type) bool {
	return c.holdsPHI(t, map[types.Type]bool{})
}

func (c *checker) holdsPHI(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		return c.holdsPHI(types.Unalias(t), seen)
	case *types.Tuple:
		for i := 0; i < t.Len(); i++ {
			if c.holdsPHI(t.At(i).Type(), seen) {
				return true
			}
		}
	case *types.Signature:
		return c.holdsPHI(t.Params(), seen) || c.holdsPHI(t.Results(), seen)
	case *types.Named:
		if o := t.Obj(); o.Pkg() != nil && o.Pkg().Path() == c.phi && o.Name() == "Sensitive" {
			return true
		}
		if c.sealedTrusted(t) {
			return true // a sealed trusted interface may hold PHI at runtime
		}
		if st, ok := t.Underlying().(*types.Struct); ok { // type N phi.Sensitive[T] keeps the guts
			for i := 0; i < st.NumFields(); i++ {
				if n, ok := types.Unalias(st.Field(i).Type()).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == c.phi {
					return true
				}
			}
		}
		for i := 0; i < t.TypeArgs().Len(); i++ {
			if c.holdsPHI(t.TypeArgs().At(i), seen) {
				return true
			}
		}
		return c.holdsPHI(t.Underlying(), seen)
	case *types.Pointer:
		return c.holdsPHI(t.Elem(), seen)
	case *types.Slice:
		return c.holdsPHI(t.Elem(), seen)
	case *types.Array:
		return c.holdsPHI(t.Elem(), seen)
	case *types.Chan:
		return c.holdsPHI(t.Elem(), seen)
	case *types.Map:
		return c.holdsPHI(t.Key(), seen) || c.holdsPHI(t.Elem(), seen)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if c.holdsPHI(t.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Interface:
		// An interface whose methods take or return PHI (a Repository with
		// Save(Patient)) is tracked as PHI: its implementations handle PHI, and a
		// value of it must not reach unchecked code any more than a Patient may.
		for i := 0; i < t.NumMethods(); i++ {
			if c.holdsPHI(t.Method(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

// sealedTrusted: a named interface from a trusted package with an unexported method
// can only be implemented by that package, so converting to it does not hide PHI
// from checks (the trusted package handles it).
func (c *checker) sealedTrusted(t types.Type) bool {
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil || !c.trusted[n.Obj().Pkg().Path()] {
		return false
	}
	it, ok := n.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	for i := 0; i < it.NumMethods(); i++ {
		if !it.Method(i).Exported() {
			return true
		}
	}
	return false
}

// constraintImpl vets type arguments the way foreignImpl vets conversions: a method
// called on a type parameter whose constraint carries PHI may be called with PHI
// (see call), so the type argument must not implement it with unchecked code.
func (c *checker) constraintImpl(id *ast.Ident, inst types.Instance) {
	var tps *types.TypeParamList
	switch o := c.info.Uses[id].(type) {
	case *types.Func:
		if sig, ok := o.Type().(*types.Signature); ok {
			tps = sig.TypeParams()
		}
	case *types.TypeName:
		if n, ok := o.Type().(*types.Named); ok {
			tps = n.TypeParams()
		}
	}
	if tps == nil {
		return
	}
	for i := 0; i < tps.Len() && i < inst.TypeArgs.Len(); i++ {
		if bound := tps.At(i).Constraint(); c.containsPHI(bound) {
			c.foreignImpl(id, inst.TypeArgs.At(i), bound)
		}
	}
}

// genericInstance flags instantiating an untrusted generic *type* with a PHI-bearing
// type argument: inside its methods the value is a bare type parameter, which the
// type-shape analysis cannot follow (red-team miss: Box[P].Show prints a T field).
func (c *checker) genericInstance(id *ast.Ident) {
	inst, ok := c.info.Instances[id]
	if !ok {
		return
	}
	c.constraintImpl(id, inst)
	tn, ok := c.info.Uses[id].(*types.TypeName)
	if !ok || tn.Pkg() == nil || c.trusted[tn.Pkg().Path()] {
		return
	}
	for i := 0; i < inst.TypeArgs.Len(); i++ {
		if c.containsPHI(inst.TypeArgs.At(i)) {
			c.report(id, "PHI002", "generic type %s instantiated with PHI-bearing %s; its methods see a bare type parameter and cannot be checked. Use a concrete type", id.Name, c.ts(inst.TypeArgs.At(i)))
			return
		}
	}
}
