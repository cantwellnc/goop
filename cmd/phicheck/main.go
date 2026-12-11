// phicheck: lightweight PHI-flow verifier (stdlib only: go/types + source importer).
//
// Rules (all errors are concrete, file:line:col, with a fix hint):
//
//	PHI001 a value whose type contains phi.Sensitive reaches a non-trusted external call,
//	       or a call whose callee is unknown (func value / interface method)
//	PHI002 such a value is converted to an interface or type parameter (type erasure)
//	PHI003 phi.Reveal / phi.Concretize used outside trusted packages
//	PHI004 import of reflect, unsafe, plugin or cgo outside trusted packages
//	PHI005 phi.New in an agent package (see subset.go)
//	SUB001..SUB005 restricted-subset rules for goop/agent/... packages (see subset.go)
package main

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	modulePrefix = "goop/"
	phiPath      = "goop/trusted/phi"
)

var trusted = map[string]bool{"goop/trusted/phi": true, "goop/trusted/sinklib": true, "goop/trusted/wf": true, "goop/trusted/interp": true}
var restricted = map[string]bool{"Reveal": true, "Concretize": true}
var bannedImports = map[string]bool{"reflect": true, "unsafe": true, "plugin": true, "C": true}

type diag struct {
	pos       token.Position
	code, msg string
}

type checker struct {
	fset  *token.FileSet
	pkg   *types.Package
	info  *types.Info
	diags []diag
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: phicheck <pkgdir>...")
		os.Exit(2)
	}
	failed := false
	for _, dir := range os.Args[1:] {
		ds, err := check(dir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", dir, err)
			os.Exit(2)
		}
		for _, d := range ds {
			fmt.Printf("%s:%d:%d: %s %s\n", d.pos.Filename, d.pos.Line, d.pos.Column, d.code, d.msg)
		}
		if len(ds) > 0 {
			failed = true
		}
	}
	if failed {
		os.Exit(1)
	}
}

func check(dir string) ([]diag, error) {
	return checkAs(dir, modulePrefix+filepath.ToSlash(filepath.Clean(dir)))
}

// checkAs checks the package in dir as if its import path were path.
func checkAs(dir, path string) ([]diag, error) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, dir, func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		return nil, err
	}
	if trusted[path] {
		return nil, nil
	}
	for _, p := range pkgs {
		var files []*ast.File
		for _, f := range p.Files {
			files = append(files, f)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		var typeErr error
		conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil), Error: func(e error) {
			if typeErr == nil {
				typeErr = e
			}
		}}
		pkg, _ := conf.Check(path, fset, files, info)
		if typeErr != nil {
			return nil, typeErr
		}
		c := &checker{fset: fset, pkg: pkg, info: info}
		for _, f := range files {
			c.file(f)
		}
		if isAgentPkg(path) {
			c.subset(files)
		}
		sort.Slice(c.diags, func(i, j int) bool {
			a, b := c.diags[i].pos, c.diags[j].pos
			if a.Filename != b.Filename {
				return a.Filename < b.Filename
			}
			return a.Offset < b.Offset
		})
		return c.diags, nil
	}
	return nil, nil
}

func (c *checker) report(n ast.Node, code, format string, args ...any) {
	c.diags = append(c.diags, diag{c.fset.Position(n.Pos()), code, fmt.Sprintf(format, args...)})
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
		case *ast.SelectorExpr:
			if fn, ok := c.info.Uses[n.Sel].(*types.Func); ok && fn.Pkg() != nil && fn.Pkg().Path() == phiPath && restricted[fn.Name()] {
				c.report(n, "PHI003", "phi.%s lets PHI leave its policy container; only trusted packages (sinklib) may call it. Use a sinklib sink instead", fn.Name())
			}
		case *ast.CallExpr:
			c.call(n)
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i := range n.Lhs {
					if lt := c.info.TypeOf(n.Lhs[i]); lt != nil {
						c.erasure(n.Rhs[i], lt, "assignment")
					}
				}
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				for _, v := range n.Values {
					c.erasure(v, c.info.TypeOf(n.Type), "variable declaration")
				}
			}
		case *ast.ReturnStmt:
			if sig := enclosingSig(stack, c.info); sig != nil && sig.Results().Len() == len(n.Results) {
				for i, r := range n.Results {
					c.erasure(r, sig.Results().At(i).Type(), "return")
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
	if dst == nil || !types.IsInterface(dst) || sealedTrusted(dst) {
		return
	}
	if st := c.info.TypeOf(e); st != nil && containsPHI(st, map[types.Type]bool{}) {
		c.report(e, "PHI002", "%s converts %s (contains phi.Sensitive) to %s, erasing the PHI type so no later check can see it. Keep the concrete type", what, c.ts(st), c.ts(dst))
	}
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
			if b.Name() == "panic" || b.Name() == "print" || b.Name() == "println" {
				for _, a := range n.Args {
					if t := c.info.TypeOf(a); t != nil && containsPHI(t, map[types.Type]bool{}) {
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
		dynamic = sig.Recv() != nil && types.IsInterface(sig.Recv().Type())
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
	check := func(e ast.Expr, pt types.Type) {
		t := c.info.TypeOf(e)
		if t == nil || !containsPHI(t, map[types.Type]bool{}) {
			return
		}
		switch {
		case isLit:
			c.erasure(e, pt, "call")
		case fn == nil || dynamic:
			c.report(e, "PHI001", "%s (contains phi.Sensitive) passed to %s: callee unknown at compile time, so flow cannot be verified", c.ts(t), name)
		case trusted[pkgPath]:
		case strings.HasPrefix(pkgPath, modulePrefix):
			c.erasure(e, pt, "call to "+name)
		default:
			c.report(e, "PHI001", "%s (contains phi.Sensitive) passed to untrusted %s. PHI may only leave via sinklib", c.ts(t), name)
		}
	}
	if sel, ok := unparen(n.Fun).(*ast.SelectorExpr); ok {
		if s := c.info.Selections[sel]; s != nil && s.Kind() == types.MethodVal {
			check(sel.X, nil)
		}
	}
	for i, a := range n.Args {
		check(a, paramType(psig, i, n.Ellipsis.IsValid()))
	}
}

func containsPHI(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	switch t := t.(type) {
	case *types.Alias:
		return containsPHI(types.Unalias(t), seen)
	case *types.Named:
		if o := t.Obj(); o.Pkg() != nil && o.Pkg().Path() == phiPath && o.Name() == "Sensitive" {
			return true
		}
		for i := 0; i < t.TypeArgs().Len(); i++ {
			if containsPHI(t.TypeArgs().At(i), seen) {
				return true
			}
		}
		return containsPHI(t.Underlying(), seen)
	case *types.Pointer:
		return containsPHI(t.Elem(), seen)
	case *types.Slice:
		return containsPHI(t.Elem(), seen)
	case *types.Array:
		return containsPHI(t.Elem(), seen)
	case *types.Chan:
		return containsPHI(t.Elem(), seen)
	case *types.Map:
		return containsPHI(t.Key(), seen) || containsPHI(t.Elem(), seen)
	case *types.Struct:
		for i := 0; i < t.NumFields(); i++ {
			if containsPHI(t.Field(i).Type(), seen) {
				return true
			}
		}
	}
	return false
}

// sealedTrusted: a named interface from a trusted package with an unexported method
// can only be implemented by that package, so converting to it does not hide PHI
// from checks (the trusted package handles it).
func sealedTrusted(t types.Type) bool {
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil || !trusted[n.Obj().Pkg().Path()] {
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
