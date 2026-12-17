package checker

import (
	"go/ast"
	"go/types"
	"strings"
)

// Rules for raw input paths that bypass the ingestion adapters. They run on non-test
// files of packages that are neither trusted nor below an ingest path:
//
//	PHI007 (*database/sql.Rows).Scan or (*database/sql.Row).Scan: a column is read into
//	       a plain destination, and the checker cannot know the column is PHI
//	PHI008 the body of an incoming *net/http.Request is read (r.Body and friends): the
//	       bytes are plain, and the checker cannot know they hold PHI
//
// Both are about where data enters, not where it goes: after the read it is a plain
// string or []byte, which no type-based rule can follow. The only sound option is to
// make the raw read itself a violation outside the packages that mint Sensitive values.
func init() { extraRules = append(extraRules, rawInputRules) }

// requestBodyFields are fields of net/http.Request that hold or lead to the request body.
var requestBodyFields = map[string]bool{"Body": true, "GetBody": true, "PostForm": true, "MultipartForm": true}

// requestBodyMethods are methods of *net/http.Request that read or serialize the body.
var requestBodyMethods = map[string]bool{
	"MultipartReader": true, "ParseMultipartForm": true, "PostFormValue": true,
	"FormFile": true, "Write": true, "WriteProxy": true,
}

// requestBodyFuncs are net/http/httputil functions that return a request's body bytes.
var requestBodyFuncs = map[string]bool{"DumpRequest": true, "DumpRequestOut": true}

func (c *checker) mayReadRaw(path string) bool {
	if c.trusted[path] {
		return true
	}
	for _, p := range c.ingest {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}

func rawInputRules(c *checker, path string, files []*ast.File) {
	if c.mayReadRaw(path) {
		return
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				// Fields are found through the selection, which knows the struct that
				// owns the field even when it is promoted from an embedded one.
				if s := c.info.Selections[n]; s != nil && s.Kind() == types.FieldVal && requestBodyFields[n.Sel.Name] && namedIs(receiverType(s), "net/http", "Request") {
					c.report(n, "PHI008", "reading http.Request.%s gives plain bytes the checker cannot follow, so PHI in the body is invisible. Read the body through an ingestion adapter (for FHIR, fhir.FromRequest)", n.Sel.Name)
				}
			case *ast.Ident:
				fn, ok := c.info.Uses[n].(*types.Func)
				if !ok || fn.Pkg() == nil {
					return true
				}
				sig, _ := fn.Type().(*types.Signature)
				if sig == nil {
					return true
				}
				if sig.Recv() == nil {
					if fn.Pkg().Path() == "net/http/httputil" && requestBodyFuncs[fn.Name()] {
						c.report(n, "PHI008", "httputil.%s returns the request body as plain bytes. Read the body through an ingestion adapter", fn.Name())
					}
					return true
				}
				switch {
				case fn.Name() == "Scan" && (namedIs(sig.Recv().Type(), "database/sql", "Rows") || namedIs(sig.Recv().Type(), "database/sql", "Row")):
					c.report(n, "PHI007", "database/sql Scan reads columns into plain destinations, so a PHI column comes back as raw text the checker cannot follow. Read through ingest/sqlrow (sqlrow.Query, sqlrow.String, sqlrow.PHIString) or put the query in an ingest package")
				case requestBodyMethods[fn.Name()] && namedIs(sig.Recv().Type(), "net/http", "Request"):
					c.report(n, "PHI008", "http.Request.%s reads or serializes the request body as plain data. Read the body through an ingestion adapter", fn.Name())
				}
			}
			return true
		})
	}
}

// namedIs reports whether t is the named type pkg.name or a pointer to it.
func namedIs(t types.Type, pkg, name string) bool {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg && n.Obj().Name() == name
}
