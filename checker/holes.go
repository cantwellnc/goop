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
//
// This is about where data enters, not where it goes: after the read it is a plain
// string, which no type-based rule can follow. The only sound option is to make the
// raw read itself a violation outside the packages that mint Sensitive values.
func init() { extraRules = append(extraRules, rawInputRules) }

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
					return true
				}
				switch {
				case fn.Name() == "Scan" && (namedIs(sig.Recv().Type(), "database/sql", "Rows") || namedIs(sig.Recv().Type(), "database/sql", "Row")):
					c.report(n, "PHI007", "database/sql Scan reads columns into plain destinations, so a PHI column comes back as raw text the checker cannot follow. Read through ingest/sqlrow (sqlrow.Query, sqlrow.String, sqlrow.PHIString) or put the query in an ingest package")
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
