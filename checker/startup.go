package checker

import (
	"go/ast"
	"go/types"
)

// startupOnly are functions outside phi that only start-up code may call, keyed by
// module-relative package path and name, with the reason shown in the diagnostic.
// They choose where trusted sinks send data, or which key protects it, so whoever
// calls them first decides for the whole process.
//
// To make another trusted function start-up only (for example a setter for a
// pseudonymisation key), add one line here. Nothing else changes.
var startupOnly = map[string]string{
	"trusted/sinklib.SetClinicianUI":    "it chooses where clinician-visible PHI is written, and the destination receives cleartext",
	"trusted/sinklib.SetLogDestination": "it chooses where log lines go, and a line can hold PHI that a policy admits to the log sink",
}

// startupUse reports a reference to a startupOnly function anywhere except in a
// non-test file of a package named main, or in a test file.
//
// The rule is "package main", not a directory: a library under cmd/ could re-export
// the setter (cmd/shim.Install(ui)), and any package importing it could then call
// it from init(), which runs before main and wins the first-call race. A main
// package cannot be imported, so only the binary's own start-up code can reach the
// setter. Every reference counts, not only calls, so `f := sinklib.SetClinicianUI`
// in a library is reported too.
func (c *checker) startupUse(id *ast.Ident, stack []ast.Node, fn *types.Func, why string) {
	var node ast.Node = id
	if len(stack) >= 2 {
		if sel, ok := stack[len(stack)-2].(*ast.SelectorExpr); ok && sel.Sel == id {
			node = sel
		}
	}
	if c.isTestFile(node.Pos()) || c.pkg.Name() == "main" {
		return
	}
	c.report(node, "PHI003", "%s may only be called from package main (start-up code), not from package %s: %s", fn.Name(), c.pkg.Name(), why)
}
