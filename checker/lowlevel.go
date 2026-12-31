package checker

import (
	"go/ast"
	"path/filepath"
	"sort"
	"strings"
)

// Low-level code outside trusted packages (PHI004, the class of `unsafe`):
//
//   - assembly (.s, .S, .sx) and prebuilt object (.syso) files in the package
//     directory, whatever their build constraints: assembly reads a Sensitive's
//     unexported fields from the argument frame, and the checker cannot see it;
//   - a function declaration without a body, which is how Go code calls assembly
//     or a //go:linkname target.
//
// cgo is rejected separately, as an error, because its files cannot be type-checked.

// lowLevelExt are the file extensions the go tool assembles or links into a package.
var lowLevelExt = map[string]bool{".s": true, ".S": true, ".sx": true, ".syso": true}

// lowLevel reports low-level files among names (any file paths of the package
// directory) and body-less function declarations in files, test files included.
func (c *checker) lowLevel(files []*ast.File, names []string) {
	var found []string
	seen := map[string]bool{}
	for _, n := range names {
		b := filepath.Base(n)
		if lowLevelExt[filepath.Ext(b)] && !seen[b] {
			seen[b] = true
			found = append(found, b)
		}
	}
	if len(found) > 0 && len(files) > 0 {
		sort.Strings(found)
		c.report(c.anchor(files).Name, "PHI004", "package has assembly or object files (%s), which can read a Sensitive's raw value unseen; only trusted packages may contain them", strings.Join(found, ", "))
	}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body == nil {
				c.report(fd.Name, "PHI004", "function %s has no body, so it is implemented in assembly or linked by name, which the checker cannot see; only trusted packages may declare one", fd.Name.Name)
			}
		}
	}
}

// anchor is the file a package-level diagnostic is reported on: the first non-test
// file by name, so the plain and test variants of a package report at one place.
func (c *checker) anchor(files []*ast.File) *ast.File {
	var best *ast.File
	bestName := ""
	for _, f := range files {
		name := c.fset.PositionFor(f.Pos(), false).Filename
		if c.isTestFile(f.Pos()) {
			name = "\xff" + name // after every non-test file
		}
		if best == nil || name < bestName {
			best, bestName = f, name
		}
	}
	return best
}
