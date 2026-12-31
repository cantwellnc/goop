// phicheck drives the checker package over package patterns, or as a vet tool:
//
//	phicheck [flags] ./...
//	go vet -vettool=$(which phicheck) ./...
//
// Exit status: 0 clean, 1 diagnostics, 2 something could not be checked.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/analysis"
	analysischecker "golang.org/x/tools/go/analysis/checker"
	"golang.org/x/tools/go/analysis/unitchecker"
	"golang.org/x/tools/go/packages"

	"github.com/cantwellnc/goop/checker"
)

// tags is the standalone -tags flag. unitchecker registers its own, so this one is
// only registered outside vet mode.
var tags string

func main() {
	if vetProtocol(os.Args[1:]) {
		vet()
	}
	flag.StringVar(&tags, "tags", "", "comma-separated build tags")
	checker.Analyzer.Flags.VisitAll(func(f *flag.Flag) { flag.Var(f.Value, f.Name, f.Usage) })
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: phicheck [flags] <package pattern or dir>...")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	ds, err := check(flag.Args()...)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phicheck:", err)
		os.Exit(2)
	}
	wd, _ := os.Getwd()
	for _, d := range ds {
		if rel, err := filepath.Rel(wd, d.pos.Filename); err == nil && filepath.IsLocal(rel) {
			d.pos.Filename = rel
		}
		fmt.Printf("%s:%d:%d: %s\n", d.pos.Filename, d.pos.Line, d.pos.Column, d.msg)
	}
	if len(ds) > 0 {
		os.Exit(1)
	}
}

// vetProtocol reports whether the arguments are the ones `go vet` passes to its tool.
func vetProtocol(args []string) bool {
	for _, a := range args {
		if a == "-V=full" || a == "-flags" || strings.HasSuffix(a, ".cfg") {
			return true
		}
	}
	return false
}

// vet answers one `go vet` invocation; it does not return.
//
// cmd/go caches a tool's success under a key that leaves out build-excluded files
// and whether the package was analyzed or was only a dependency, so a later run
// could reuse a pass that never looked at the code. It caches only if the tool
// writes the facts file. phicheck has no facts, so it never writes one.
func vet() {
	last := len(os.Args) - 1
	if name := os.Args[last]; strings.HasSuffix(name, ".cfg") {
		uncached, depOnly, err := uncachedConfig(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, "phicheck:", err)
			os.Exit(2)
		}
		if depOnly {
			os.Exit(0)
		}
		os.Args[last] = uncached
	}
	unitchecker.Main(checker.Analyzer) // exits
}

// uncachedConfig copies a vet config, discarding the facts output. depOnly means
// go vet wants only facts from this package.
func uncachedConfig(name string) (copied string, depOnly bool, err error) {
	b, err := os.ReadFile(name)
	if err != nil {
		return "", false, err
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", false, err
	}
	if cfg["VetxOnly"] == true {
		return "", true, nil
	}
	cfg["VetxOutput"] = os.DevNull
	if b, err = json.Marshal(cfg); err != nil {
		return "", false, err
	}
	copied = filepath.Join(filepath.Dir(name), "phicheck.cfg") // go vet removes the directory
	return copied, false, os.WriteFile(copied, b, 0o600)
}

type diag struct {
	pos       token.Position
	code, msg string // msg begins with code
}

type result struct {
	fset  *token.FileSet
	diags map[diag]int // how many times one package variant reported it
}

// add records one package variant's findings. Variants repeat each other's, so
// keep the highest count rather than the sum.
func (r result) add(ds []analysis.Diagnostic) {
	n := map[diag]int{}
	for _, d := range ds {
		pos := r.fset.Position(d.Pos)
		pos.Offset = 0
		k := diag{pos, d.Category, d.Message}
		n[k]++
		r.diags[k] = max(r.diags[k], n[k])
	}
}

// check loads the patterns (a bare directory name is accepted too) with their
// test variants and runs the analyzer over every package. It returns an error if
// anything that was asked for cannot be checked.
func check(args ...string) ([]diag, error) {
	var patterns []string
	for _, a := range args {
		if fi, err := os.Stat(strings.TrimSuffix(a, "/...")); err == nil && fi.IsDir() && !filepath.IsAbs(a) && a != "." && !strings.HasPrefix(a, "./") && !strings.HasPrefix(a, "..") {
			a = "./" + a
		}
		patterns = append(patterns, a)
	}
	res := result{token.NewFileSet(), map[diag]int{}}
	cfg := &packages.Config{
		Mode:  packages.LoadSyntax | packages.NeedModule,
		Tests: true,
		Fset:  res.fset,
	}
	if tags != "" {
		cfg.BuildFlags = []string{"-tags=" + tags}
		// CheckDir loads imports with the go command's defaults.
		os.Setenv("GOFLAGS", strings.TrimSpace(os.Getenv("GOFLAGS")+" -tags="+tags))
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, err
	}

	var roots []*packages.Package
	excluded := map[string]bool{} // directories where no file matches the build constraints
	covered := map[string]bool{}
	for _, p := range pkgs {
		for _, f := range append(append([]string{}, p.GoFiles...), p.IgnoredFiles...) {
			covered[resolve(filepath.Dir(f))] = true
		}
		switch {
		case isTestMain(p):
		case len(p.GoFiles) == 0 && len(goFiles(p.IgnoredFiles)) > 0:
			excluded[filepath.Dir(goFiles(p.IgnoredFiles)[0])] = true
		default:
			roots = append(roots, p)
		}
	}
	// Wildcards silently skip fully excluded directories; find them ourselves.
	for _, pat := range patterns {
		if err := findUncovered(pat, pkgs, covered, excluded); err != nil {
			return nil, err
		}
	}
	if len(roots) == 0 && len(excluded) == 0 {
		return nil, fmt.Errorf("no packages match %s", strings.Join(args, " "))
	}
	if err := loadErrors(roots); err != nil {
		return nil, err
	}
	if err := requirePHI(cfg, roots); err != nil {
		return nil, err
	}

	if len(roots) > 0 {
		graph, err := analysischecker.Analyze([]*analysis.Analyzer{checker.Analyzer}, roots, nil)
		if err != nil {
			return nil, err
		}
		for _, act := range graph.Roots {
			if act.Err != nil {
				return nil, fmt.Errorf("%s: %w", act.Package.PkgPath, act.Err)
			}
			res.add(act.Diagnostics)
		}
	}
	for dir := range excluded {
		module, path, err := importPath(dir)
		if err != nil {
			return nil, err
		}
		ds, err := checker.CheckDir(res.fset, dir, path, module)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		res.add(ds)
	}

	var out []diag
	for d, n := range res.diags {
		for range n {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.pos.Filename != b.pos.Filename {
			return a.pos.Filename < b.pos.Filename
		}
		if a.pos.Line != b.pos.Line {
			return a.pos.Line < b.pos.Line
		}
		if a.pos.Column != b.pos.Column {
			return a.pos.Column < b.pos.Column
		}
		return a.msg < b.msg
	})
	return out, nil
}

// resolve follows symlinks, so two spellings of one directory compare equal.
func resolve(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

func goFiles(names []string) []string {
	var out []string
	for _, n := range names {
		if strings.HasSuffix(n, ".go") {
			out = append(out, n)
		}
	}
	return out
}

// isTestMain matches the main package the go tool generates to run tests. Its
// only file lives in the build cache and has no .go suffix.
func isTestMain(p *packages.Package) bool {
	return p.Name == "main" && strings.HasSuffix(p.PkgPath, ".test") && len(p.GoFiles) > 0 && len(goFiles(p.GoFiles)) == 0
}

func loadErrors(roots []*packages.Package) error {
	var msgs []string
	seen := map[string]bool{}
	packages.Visit(roots, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			if m := e.Error(); !seen[m] {
				seen[m] = true
				msgs = append(msgs, m)
			}
		}
	})
	if len(msgs) > 0 {
		return errors.New("packages could not be loaded:\n" + strings.Join(msgs, "\n"))
	}
	return nil
}

// requirePHI fails when a module has no package at the configured phi path: with a
// wrong path nothing counts as PHI and every package would pass.
func requirePHI(cfg *packages.Config, roots []*packages.Package) error {
	seen := map[string]bool{}
	for _, p := range roots {
		if p.Module == nil || seen[p.Module.Path] {
			continue
		}
		seen[p.Module.Path] = true
		path, err := checker.PHIPackage(p.Module.Path)
		if err != nil {
			return err
		}
		found, err := packages.Load(&packages.Config{Mode: packages.NeedName | packages.NeedFiles, Dir: p.Module.Dir, BuildFlags: cfg.BuildFlags}, path)
		if err != nil {
			return err
		}
		if len(found) != 1 || len(found[0].Errors) > 0 || len(found[0].GoFiles) == 0 {
			return fmt.Errorf("no PHI package at %s; add `require %s` to module %s (with a replace directive or go.work for local development) or set -phi", path, checker.Goop, p.Module.Path)
		}
	}
	return nil
}

// findUncovered adds to excluded the directories under a wildcard pattern that
// hold Go files but that no loaded package accounts for. It skips what the go
// tool's wildcards skip by design: testdata, vendor, "_x", ".x" and nested modules.
func findUncovered(pattern string, pkgs []*packages.Package, covered, excluded map[string]bool) error {
	root, ok := strings.CutSuffix(pattern, "/...")
	if !ok {
		return nil
	}
	if fi, err := os.Stat(root); err != nil || !fi.IsDir() { // an import path pattern
		dir := ""
		for _, p := range pkgs {
			if m := p.Module; m != nil && (root == m.Path || strings.HasPrefix(root, m.Path+"/")) {
				dir = filepath.Join(m.Dir, strings.TrimPrefix(root, m.Path))
			}
		}
		if dir == "" {
			return nil
		}
		root = dir
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		hidden := strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".")
		if d.IsDir() {
			if path != root {
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil || hidden || name == "testdata" || name == "vendor" {
					return filepath.SkipDir
				}
			}
		} else if !hidden && strings.HasSuffix(name, ".go") && !covered[resolve(filepath.Dir(path))] {
			excluded[filepath.Dir(path)] = true
		}
		return nil
	})
}

// importPath returns the module of dir and dir's import path within it.
func importPath(dir string) (module, path string, err error) {
	gomod, err := goOutput(dir, "env", "GOMOD")
	if err != nil {
		return "", "", err
	}
	gomod = []byte(strings.TrimSpace(string(gomod)))
	if len(gomod) == 0 || string(gomod) == os.DevNull {
		return "", "", fmt.Errorf("%s is not inside a module", dir)
	}
	out, err := goOutput(dir, "mod", "edit", "-json", string(gomod))
	if err != nil {
		return "", "", err
	}
	var mod struct{ Module struct{ Path string } }
	if err := json.Unmarshal(out, &mod); err != nil {
		return "", "", err
	}
	root, err := filepath.EvalSymlinks(filepath.Dir(string(gomod)))
	if err != nil {
		return "", "", err
	}
	rel, err := filepath.Rel(root, resolve(dir))
	if err != nil {
		return "", "", err
	}
	path = mod.Module.Path
	if rel != "." {
		path += "/" + filepath.ToSlash(rel)
	}
	return mod.Module.Path, path, nil
}

func goOutput(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	return cmd.Output()
}
