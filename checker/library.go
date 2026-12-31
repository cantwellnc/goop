package checker

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Entries for the library API of docs/16-library-api.md. They extend the tables in
// checker.go from init(), so this file is the whole checker change.
func init() {
	// DecodeJSON gives each decoded Sensitive the policy its struct tag names: it
	// mints PHI like New, so only ingest and trusted packages may call it (PHI005).
	ingestOnly["DecodeJSON"] = true
	// Whoever sets the key can link or forge pseudonyms; the first call wins.
	startupOnly["trusted/phi.SetPseudonymKey"] = "it chooses the key behind every pseudonym, and its holder can link or forge them"
	extraRules = append(extraRules, libraryRules)
}

func libraryRules(c *checker, _ string, files []*ast.File) {
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.StructType:
				c.phiTags(n)
			case *ast.FuncDecl:
				if n.Body != nil {
					c.constantKey(n.Body)
				}
			case *ast.FuncLit:
				c.constantKey(n.Body)
			}
			return true
		})
	}
}

// phiTags reports a `phi` struct tag that is not a reviewed grant or "-". DecodeJSON
// refuses such a tag at run time; this makes a typo, or an attempt to name a sink such
// as `phi:"log"`, a build failure instead. The tag chooses a policy, so it is PHI005.
func (c *checker) phiTags(st *ast.StructType) {
	for _, fld := range st.Fields.List {
		if fld.Tag == nil {
			continue
		}
		raw, err := strconv.Unquote(fld.Tag.Value)
		if err != nil {
			continue
		}
		v, ok := tagLookup(raw, "phi")
		if !ok || v == "-" || slices.Contains(phi.GrantNames(), v) {
			continue
		}
		c.report(fld.Tag, "PHI005", "phi tag %q is not a reviewed grant; a phi tag names one of %s, or \"-\" for none. To admit another sink, add a grant in trusted/phi/grants.go with a CODEOWNERS review", v, strings.Join(phi.GrantNames(), ", "))
	}
}

// constantKey reports phi.SetPseudonymKey given a key that is a constant: a literal,
// []byte("..."), or a local variable that the same function assigns a constant to
// (the "fallback when the env var is unset" pattern). A key in the source is readable
// by anyone with the repository, who can then link or forge every pseudonym.
func (c *checker) constantKey(body *ast.BlockStmt) {
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false // checked on its own
		}
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 || !c.isPhiFunc(call.Fun, "SetPseudonymKey") {
			return true
		}
		arg := unparen(call.Args[0])
		if c.constantBytes(arg) {
			c.report(arg, "PHI003", "the pseudonym key is a constant in the source; anyone with the repository can link or forge pseudonyms. Read it from a secret store at start-up and fail if it is missing")
			return true
		}
		id, ok := arg.(*ast.Ident)
		if !ok {
			return true
		}
		v, ok := c.info.Uses[id].(*types.Var)
		if !ok {
			return true
		}
		if pos := c.constantAssign(body, v); pos.IsValid() {
			c.report(arg, "PHI003", "the pseudonym key %s can be a constant set in this function (line %d); anyone with the repository can link or forge pseudonyms. Fail at start-up when the key is missing instead of falling back", id.Name, c.fset.Position(pos).Line)
		}
		return true
	})
}

// constantAssign returns the position of an assignment of a constant to v in body.
func (c *checker) constantAssign(body *ast.BlockStmt, v *types.Var) token.Pos {
	var at token.Pos
	ast.Inspect(body, func(n ast.Node) bool {
		if at.IsValid() {
			return false
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) {
				return true
			}
			for i, l := range n.Lhs {
				if id, ok := l.(*ast.Ident); ok && c.objOf(id) == v && c.constantBytes(unparen(n.Rhs[i])) {
					at = n.Pos()
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if i < len(n.Values) && c.info.Defs[name] == v && c.constantBytes(unparen(n.Values[i])) {
					at = n.Pos()
				}
			}
		}
		return true
	})
	return at
}

func (c *checker) objOf(id *ast.Ident) types.Object {
	if o := c.info.Defs[id]; o != nil {
		return o
	}
	return c.info.Uses[id]
}

// constantBytes reports a constant, a conversion of a constant ([]byte("k")), or a
// composite literal whose elements are all constants.
func (c *checker) constantBytes(e ast.Expr) bool {
	if tv, ok := c.info.Types[e]; ok && tv.Value != nil {
		return true
	}
	switch e := e.(type) {
	case *ast.CallExpr:
		if tv, ok := c.info.Types[e.Fun]; ok && tv.IsType() && len(e.Args) == 1 {
			return c.constantBytes(unparen(e.Args[0]))
		}
	case *ast.CompositeLit:
		for _, el := range e.Elts {
			if !c.constantBytes(unparen(el)) {
				return false
			}
		}
		return true
	}
	return false
}

func (c *checker) isPhiFunc(fun ast.Expr, name string) bool {
	var id *ast.Ident
	switch f := unparen(fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return false
	}
	fn, ok := c.info.Uses[id].(*types.Func)
	return ok && fn.Name() == name && fn.Pkg() != nil && fn.Pkg().Path() == c.phi
}

// tagLookup is reflect.StructTag.Lookup without reflect, which the checker's own PHI004
// forbids outside trusted packages: the conventional `key:"value" key:"value"` form.
func tagLookup(tag, key string) (string, bool) {
	for tag != "" {
		tag = strings.TrimLeft(tag, " ")
		i := strings.IndexByte(tag, ':')
		if i <= 0 || i+1 >= len(tag) || tag[i+1] != '"' || strings.ContainsAny(tag[:i], " \"") {
			return "", false
		}
		name := tag[:i]
		q, err := strconv.QuotedPrefix(tag[i+1:])
		if err != nil {
			return "", false
		}
		tag = tag[i+1+len(q):]
		if name == key {
			v, err := strconv.Unquote(q)
			return v, err == nil
		}
	}
	return "", false
}
