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
	diags  []analysis.Diagnostic
}

// check runs the PHI rules and then the extra rules over one type-checked package.
// path is the import path of the package under test (without any "_test" suffix).
func (c *checker) check(path string, files []*ast.File) {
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
			c.report(imp, "PHI004", "import %q can bypass type-based encapsulation; only trusted packages may use it", p)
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
		}
		return true
	})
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
		c.report(node, "PHI003", "phi.%s lets PHI leave its policy container; only trusted packages (sinklib) may call it. Use a sinklib sink instead", fn.Name())
		return
	}
	if c.isTestFile(node.Pos()) {
		return // tests may build fixtures; production code may not
	}
	for _, p := range c.ingest {
		if strings.HasPrefix(c.pkg.Path(), p+"/") {
			return
		}
	}
	c.report(node, "PHI005", "phi.%s mints a Sensitive value with a caller-chosen policy; only %s and %s/trusted may call it. Take the Sensitive value from the Event or an ingestion adapter", fn.Name(), strings.Join(c.ingest, ", "), c.module)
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
	if c.containsPHI(st) {
		c.report(e, "PHI002", "%s converts %s (contains phi.Sensitive) to %s, erasing the PHI type so no later check can see it. Keep the concrete type", what, c.ts(st), c.ts(dst))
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
		case fn == nil || dynamic:
			c.report(e, "PHI001", "%s (contains phi.Sensitive) passed to %s: callee unknown at compile time, so flow cannot be verified", c.ts(t), name)
		case pureStd(fn):
		case c.trusted[pkgPath]:
		case c.local(pkgPath):
			c.erasureT(e, t, pt, "call to "+name)
		case tp:
			if pt != nil && types.IsInterface(pt) {
				c.report(e, "PHI001", "%s (type parameter, may carry PHI) passed to untrusted %s. Keep PHI-typed values out of generic code that prints", c.ts(t), name)
			}
		default:
			c.report(e, "PHI001", "%s (contains phi.Sensitive) passed to untrusted %s. PHI may only leave via sinklib", c.ts(t), name)
		}
	}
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

// genericInstance flags instantiating an untrusted generic *type* with a PHI-bearing
// type argument: inside its methods the value is a bare type parameter, which the
// type-shape analysis cannot follow (red-team miss: Box[P].Show prints a T field).
func (c *checker) genericInstance(id *ast.Ident) {
	inst, ok := c.info.Instances[id]
	if !ok {
		return
	}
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
