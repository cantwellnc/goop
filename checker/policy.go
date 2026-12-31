package checker

import (
	"go/ast"
	"go/types"
	"strings"
)

// Policy forging (PHI005, with phi.New and phi.AllowOnly). phi.Policy is a plain
// func type, so outside ingest and trusted packages any func(phi.Sink) bool converts
// to it. An API under ingest/ that accepted one would mint for anyone with a
// caller-written policy (audit finding W1). The ingestion APIs take a reviewed
// grant (ingest/grant) instead; this rule keeps a new one from taking a Policy
// unnoticed. In non-test files outside ingest and trusted packages it reports:
//
//   - any use of the type name phi.Policy (a conversion, declaration or field);
//   - a value of another type that is converted to phi.Policy implicitly: a func
//     literal or func value passed as an argument, assigned, or put in a
//     composite literal where a phi.Policy is expected.
//
// A phi.Policy value obtained from ingest code (grant.Served.Policy()) is not
// reported: it is a reviewed policy, and outside ingest nothing accepts it.
func init() { extraRules = append(extraRules, policyRules) }

func (c *checker) isPolicy(t types.Type) bool {
	n, ok := t.(*types.Named) // no Unalias: an alias of Policy is caught by its name
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == c.phi && n.Obj().Name() == "Policy"
}

// toPolicy reports e if it is converted to phi.Policy because of its target type.
func (c *checker) toPolicy(e ast.Expr, target types.Type) {
	if target == nil || !c.isPolicy(types.Unalias(target)) {
		return
	}
	if t := c.info.TypeOf(e); t == nil || c.isPolicy(types.Unalias(t)) {
		return
	}
	if tv, ok := c.info.Types[e]; ok && tv.IsNil() {
		return // a nil Policy admits nothing
	}
	c.report(e, "PHI005", "a func converted to phi.Policy here is a caller-written policy; only %s and %s/trusted may write one. Name a reviewed grant from ingest/grant instead", joinIngest(c), c.module)
}

func joinIngest(c *checker) string { return strings.Join(c.ingest, ", ") }

func policyRules(c *checker, path string, files []*ast.File) {
	if c.mayReadRaw(path) {
		return
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				if tn, ok := c.info.Uses[n].(*types.TypeName); ok && c.isPolicy(tn.Type()) {
					c.report(n, "PHI005", "phi.Policy names a caller-written policy; only %s and %s/trusted may write one. Name a reviewed grant from ingest/grant instead", joinIngest(c), c.module)
				}
			case *ast.CallExpr:
				sig, _ := types.Unalias(c.info.TypeOf(n.Fun)).(*types.Signature)
				if sig == nil {
					return true
				}
				ps := sig.Params()
				for i, a := range n.Args {
					var pt types.Type
					switch {
					case sig.Variadic() && i >= ps.Len()-1 && !n.Ellipsis.IsValid():
						if s, ok := ps.At(ps.Len() - 1).Type().(*types.Slice); ok {
							pt = s.Elem()
						}
					case i < ps.Len():
						pt = ps.At(i).Type()
					}
					c.toPolicy(a, pt)
				}
			case *ast.AssignStmt:
				if len(n.Lhs) == len(n.Rhs) {
					for i := range n.Lhs {
						c.toPolicy(n.Rhs[i], c.info.TypeOf(n.Lhs[i]))
					}
				}
			case *ast.CompositeLit:
				t := c.info.TypeOf(n)
				if t == nil {
					return true
				}
				switch u := t.Underlying().(type) {
				case *types.Struct:
					for i, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							if id, ok := kv.Key.(*ast.Ident); ok {
								if v, ok := c.info.Uses[id].(*types.Var); ok {
									c.toPolicy(kv.Value, v.Type())
								}
							}
						} else if i < u.NumFields() {
							c.toPolicy(e, u.Field(i).Type())
						}
					}
				case *types.Slice, *types.Array, *types.Map:
					var et types.Type
					switch u := u.(type) {
					case *types.Slice:
						et = u.Elem()
					case *types.Array:
						et = u.Elem()
					case *types.Map:
						et = u.Elem()
					}
					for _, e := range n.Elts {
						if kv, ok := e.(*ast.KeyValueExpr); ok {
							e = kv.Value
						}
						c.toPolicy(e, et)
					}
				}
			}
			return true
		})
	}
}
