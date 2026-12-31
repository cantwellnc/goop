// Package checker is a lightweight PHI-flow verifier built on go/analysis.
//
// Rules (all errors are concrete, file:line:col, with a fix hint):
//
//	PHI001 a value whose type contains phi.Sensitive reaches a non-trusted external call,
//	       an interface method declared outside the module, a function value through a
//	       parameter that erases its type, or a function value from unchecked code
//	PHI002 such a value is converted to an interface or type parameter (type erasure)
//	PHI003 phi.Reveal / phi.Concretize / phi.Admits used outside trusted packages, or a
//	       start-up-only setter (startup.go) referenced outside package main
//	PHI004 import of reflect, unsafe, plugin or cgo, assembly or .syso files, or a function
//	       declaration without a body, outside trusted packages
//	PHI005 phi.New / phi.AllowOnly, the type name phi.Policy, or a func converted to
//	       phi.Policy, outside ingestion and trusted packages
//	PHI007 database/sql (*Rows).Scan / (*Row).Scan, or sinklib DB.QueryRows / (*Rows).Scan,
//	       outside ingestion and trusted packages
//	PHI008 reading the body of an incoming *http.Request outside ingestion and trusted packages
//
//	PHI009 an error, log line or print in an ingestion package carries non-constant data
//	PHI010 a URL, or request URL/query/header/form data, reaches an error, log line or print
//
// The phi and trusted packages are goop's, by import path (github.com/cantwellnc/goop/trusted/{phi,sinklib}),
// whether goop is the analyzed module or a dependency of it. Ingestion packages are
// <module>/ingest, or those listed in the module's phicheck.json, and github.com/cantwellnc/goop/ingest.
package checker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/packages"
)

// Analyzer reports PHI001 to PHI005 and PHI007 to PHI010 (PHI006 is reserved). Every message begins with its code, which is
// also the diagnostic's Category.
var Analyzer = &analysis.Analyzer{
	Name: "phicheck",
	Doc:  "check that PHI (phi.Sensitive) only leaves the program through trusted sinks",
	Run:  run,
}

var flags struct{ module, phi, trusted, ingest string }

func init() {
	Analyzer.Flags.StringVar(&flags.module, "module", "", "module path the defaults below are derived from (default: the analyzed module)")
	Analyzer.Flags.StringVar(&flags.phi, "phi", "", "import path of the package declaring Sensitive (default "+Goop+"/trusted/phi)")
	Analyzer.Flags.StringVar(&flags.trusted, "trusted", "", "comma-separated import paths of trusted packages, replacing "+Goop+"/trusted/phi and "+Goop+"/trusted/sinklib (the phi package is always trusted)")
	Analyzer.Flags.StringVar(&flags.ingest, "ingest", "", "comma-separated import paths; packages at or below them may mint Sensitive values (default <module>/ingest, or the \"ingest\" list in "+ConfigFile+", plus "+Goop+"/ingest)")
}

// Goop is the module path of this repository. Its trusted packages are trusted by
// import path in every module that requires it, so a service imports them instead of
// copying them. cmd/phicheck's tests check that it matches go.mod.
const Goop = "github.com/cantwellnc/goop"

// ConfigFile, at the root of the analyzed module, lists that module's own ingestion
// packages, relative to the module: {"ingest": ["ingest", "internal/adapters"]}.
// It decides where phi.New may be called and where PHI009 applies, so give it a
// human owner in CODEOWNERS.
const ConfigFile = "phicheck.json"

// config holds the package paths the rules depend on.
type config struct {
	module, phi string
	trusted     map[string]bool
	ingest      []string
}

// newConfig derives the package paths for a module whose root directory is dir
// (empty when unknown; then no ConfigFile is read).
func newConfig(module, dir string) (config, error) {
	if flags.module != "" {
		module = flags.module
	}
	if module == "" {
		return config{}, errors.New("cannot determine the module path; run inside a module or set -module")
	}
	c := config{module: module, phi: Goop + "/trusted/phi", trusted: map[string]bool{}}
	if flags.phi != "" {
		c.phi = flags.phi
	}
	if flags.trusted != "" {
		for _, p := range list(flags.trusted) {
			c.trusted[p] = true
		}
	} else {
		// Trusted by goop's import path only. A package of the analyzed module is never
		// trusted by default, so a copy of trusted/ inside a service is checked like any
		// other code (an agent could otherwise add a Reveal helper to the copy).
		for rel := range trusted {
			c.trusted[Goop+"/"+rel] = true
		}
	}
	c.trusted[c.phi] = true
	if flags.ingest != "" {
		c.ingest = list(flags.ingest)
		return c, nil
	}
	own, err := readConfig(dir)
	if err != nil {
		return config{}, err
	}
	if own == nil {
		own = []string{"ingest"}
	}
	for _, rel := range own {
		c.ingest = append(c.ingest, module+"/"+rel)
	}
	if module != Goop {
		c.ingest = append(c.ingest, Goop+"/ingest")
	}
	return c, nil
}

// readConfig returns the module-relative ingest list from dir's ConfigFile, or nil
// when there is no such file.
func readConfig(dir string) ([]string, error) {
	if dir == "" {
		return nil, nil
	}
	name := filepath.Join(dir, ConfigFile)
	b, err := os.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f struct {
		Ingest []string `json:"ingest"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if f.Ingest == nil {
		return nil, fmt.Errorf("%s: no \"ingest\" list", name)
	}
	out := []string{}
	for _, p := range f.Ingest {
		p = strings.Trim(filepath.ToSlash(strings.TrimSpace(p)), "/")
		if p == "" || p == "." || strings.Contains(p, "..") || filepath.IsAbs(p) {
			return nil, fmt.Errorf("%s: ingest entry %q must be a directory relative to the module root", name, p)
		}
		out = append(out, p)
	}
	return out, nil
}

// moduleRoot returns the nearest directory at or above dir holding a go.mod, or "".
func moduleRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

func list(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.Trim(strings.TrimSpace(p), "/"); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// PHIPackage returns the import path of the phi package for a module.
func PHIPackage(module string) (string, error) {
	c, err := newConfig(module, "")
	return c.phi, err
}

// local reports whether path is a package that is itself checked: one of the
// analyzed module that "./..." covers, or one of goop's ingestion packages, which
// goop's own CI checks. The go tool leaves testdata, "_x" and ".x" directories out
// of wildcards although they can still be imported.
func (c config) local(path string) bool {
	if path == Goop+"/ingest" || strings.HasPrefix(path, Goop+"/ingest/") {
		return !hidden(strings.TrimPrefix(path, Goop+"/"))
	}
	if path == c.module {
		return true
	}
	rel, ok := strings.CutPrefix(path, c.module+"/")
	if !ok {
		return false
	}
	return !hidden(rel)
}

// hidden reports whether a relative package path is left out of "./...".
func hidden(rel string) bool {
	for _, e := range strings.Split(rel, "/") {
		if e == "testdata" || strings.HasPrefix(e, "_") || strings.HasPrefix(e, ".") {
			return true
		}
	}
	return false
}

func run(pass *analysis.Pass) (any, error) {
	module := ""
	if pass.Module != nil {
		module = pass.Module.Path
	}
	dir := ""
	if len(pass.Files) > 0 {
		dir = moduleRoot(filepath.Dir(pass.Fset.PositionFor(pass.Files[0].Package, false).Filename))
	}
	cfg, err := newConfig(module, dir)
	if err != nil {
		return nil, err
	}
	c := &checker{config: cfg, fset: pass.Fset, pkg: pass.Pkg, info: pass.TypesInfo}

	// An external test package consists of _test.go files only.
	path := pass.Pkg.Path()
	if strings.HasSuffix(pass.Pkg.Name(), "_test") && allFiles(pass.Files, c.isTestFile) {
		path = strings.TrimSuffix(path, "_test")
	}
	if c.trusted[path] {
		return nil, nil
	}

	// Files left out by build constraints are still code in this repository, and
	// the pass does not include them. Check the whole directory from source.
	for _, name := range pass.IgnoredFiles {
		if strings.HasSuffix(name, ".go") {
			ds, err := CheckDir(pass.Fset, filepath.Dir(name), path, cfg.module)
			if err != nil {
				return nil, err
			}
			for _, d := range ds {
				pass.Report(d)
			}
			return nil, nil
		}
	}

	// With cgo the pass sees rewritten files without `import "C"`.
	for _, f := range pass.Files {
		for _, g := range f.Comments {
			if g.Pos() < f.Package && strings.Contains(g.Text(), "Code generated by cmd/cgo") {
				return nil, fmt.Errorf("could not import C: %s uses cgo, which cannot be checked outside trusted packages", pass.Pkg.Path())
			}
		}
	}

	c.lowLevel(pass.Files, append(append([]string{}, pass.OtherFiles...), pass.IgnoredFiles...))
	c.check(path, pass.Files)
	for _, d := range c.diags {
		pass.Report(d)
	}
	return nil, nil
}

func allFiles(files []*ast.File, f func(token.Pos) bool) bool {
	for _, file := range files {
		if !f(file.Pos()) {
			return false
		}
	}
	return true
}

// CheckDir parses every .go file in dir, whatever its build constraints,
// type-checks each package name found there and checks it as if the directory's
// import path were path. It fails if any of them cannot be type-checked.
func CheckDir(fset *token.FileSet, dir, path, module string) ([]analysis.Diagnostic, error) {
	cfg, err := newConfig(module, moduleRoot(dir))
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	groups := map[string][]*ast.File{}
	var others []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !strings.HasSuffix(e.Name(), ".go") {
			others = append(others, e.Name())
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		groups[f.Name.Name] = append(groups[f.Name.Name], f)
	}
	if cfg.trusted[path] {
		return nil, nil
	}
	var names []string
	for n := range groups {
		names = append(names, n)
	}
	sort.Strings(names)
	var all []analysis.Diagnostic
	for _, name := range names {
		files := groups[name]
		pp := path
		if strings.HasSuffix(name, "_test") {
			pp = path + "_test"
		}
		imp, err := newImporter(fset, dir, files)
		if err != nil {
			return nil, err
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Instances: map[*ast.Ident]types.Instance{}}
		var typeErr error
		conf := types.Config{Importer: imp, Error: func(e error) {
			if typeErr == nil {
				typeErr = e
			}
		}}
		pkg, _ := conf.Check(pp, fset, files, info)
		if typeErr != nil {
			return nil, typeErr
		}
		c := &checker{config: cfg, fset: fset, pkg: pkg, info: info}
		c.lowLevel(files, others)
		c.check(path, files)
		all = append(all, c.diags...)
	}
	return all, nil
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// newImporter loads everything files import, resolved from dir.
func newImporter(fset *token.FileSet, dir string, files []*ast.File) (types.Importer, error) {
	want := map[string]bool{}
	for _, f := range files {
		for _, spec := range f.Imports {
			if p, err := strconv.Unquote(spec.Path.Value); err == nil && p != "C" {
				want[p] = true
			}
		}
	}
	loaded := map[string]*packages.Package{}
	if len(want) > 0 {
		var patterns []string
		for p := range want {
			patterns = append(patterns, p)
		}
		pkgs, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedTypes, Dir: dir, Fset: fset}, patterns...)
		if err != nil {
			return nil, err
		}
		for _, p := range pkgs {
			loaded[p.PkgPath] = p
		}
	}
	return importerFunc(func(path string) (*types.Package, error) {
		p := loaded[path]
		switch {
		case p == nil:
			return nil, fmt.Errorf("package %q is not available", path)
		case len(p.Errors) > 0:
			return nil, p.Errors[0]
		}
		return p.Types, nil
	}), nil
}
