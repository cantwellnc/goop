package main

import (
	"bufio"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const checkedDirective = "//phi:" + "checked"

var (
	anyDirective   = regexp.MustCompile(`(?i)^(//|/\*)\s*phi\s*:\s*checked`)
	exactDirective = regexp.MustCompile(`^//phi:checked(\s.*)?$`)
	lineDirective  = regexp.MustCompile(`^(//line |/\*line ).*:[0-9]+(\*/)?$`)
	wantComment    = regexp.MustCompile(`^// want((?: PHI[0-9]{3})+)$`)
)

type module struct {
	path    string          // module path from go.mod
	canary  string          // module-relative canary directory
	checked map[string]bool // directories carrying the directive
	scanned map[string]bool
}

// scanModule reads every package "./..." would cover, looking for the directive and
// for source constructs that would let code dodge the gate.
func scanModule(root, canary string, exclude *regexp.Regexp) (*module, error) {
	modPath, err := modulePath(root)
	if err != nil {
		return nil, err
	}
	m := &module{path: modPath, canary: canary, checked: map[string]bool{}, scanned: map[string]bool{}}
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() {
			return nil
		}
		if p != root {
			if hidden(e.Name()) {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(p, "go.mod")); err == nil {
				return filepath.SkipDir // nested module
			}
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if exclude != nil && rel != "." && exclude.MatchString(filepath.ToSlash(rel)) {
			return filepath.SkipDir
		}
		return m.scanDir(root, filepath.ToSlash(rel))
	})
	return m, err
}

func modulePath(root string) (string, error) {
	f, err := os.Open(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if fields := strings.Fields(s.Text()); len(fields) >= 2 && fields[0] == "module" {
			if p, err := strconv.Unquote(fields[1]); err == nil {
				return p, nil
			}
			return fields[1], nil
		}
	}
	return "", errors.New("go.mod has no module line")
}

// hidden reports whether "./..." skips a slash-separated directory path. Code can
// still import such a package.
func hidden(dir string) bool {
	for _, name := range strings.Split(dir, "/") {
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor" {
			return true
		}
	}
	return false
}

// scanDir reads the .go files of one directory, whatever their build constraints.
func (m *module) scanDir(root, dir string) error {
	if m.scanned[dir] {
		return nil
	}
	m.scanned[dir] = true
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(dir)))
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		rel := path.Join(dir, e.Name())
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(rel)), nil, parser.ParseComments)
		if err != nil {
			return fmt.Errorf("cannot parse %s, so cannot tell whether it opts in to %s: %w", rel, checkedDirective, err)
		}
		if err := m.scanFile(fset, f, dir, rel); err != nil {
			return err
		}
	}
	return nil
}

func (m *module) scanFile(fset *token.FileSet, f *ast.File, dir, rel string) error {
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if p == path.Join(m.path, m.canary) {
			return fmt.Errorf("%s imports the canary package; its violations are excluded from the gate, so no code may use it", rel)
		}
		if local, ok := strings.CutPrefix(p, m.path+"/"); ok && hidden(local) {
			return fmt.Errorf("%s imports %s, which ./... does not list, so the checker would never see it", rel, p)
		}
	}
	for _, group := range f.Comments {
		for _, c := range group.List {
			pos := fset.PositionFor(c.Pos(), false)
			switch {
			case lineDirective.MatchString(c.Text) && (pos.Column == 1 || strings.HasPrefix(c.Text, "/*")):
				return fmt.Errorf("%s:%d: line directive would let a diagnostic be reported against another file", rel, pos.Line)
			case exactDirective.MatchString(c.Text):
				m.checked[dir] = true
			case anyDirective.MatchString(c.Text):
				return fmt.Errorf("%s:%d: malformed directive %q; write exactly %s", rel, pos.Line, c.Text, checkedDirective)
			}
		}
	}
	return nil
}

// verifyCanary requires the diagnostics in the canary directory to be exactly those its
// "// want" comments announce, and returns the remaining diagnostics.
func verifyCanary(root, canary string, diags []diagnostic) ([]diagnostic, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(canary)))
	if err != nil {
		return nil, fmt.Errorf("canary: %w", err)
	}
	type key struct {
		file string
		line int
		code string
	}
	want := map[key]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		rel := path.Join(canary, e.Name())
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, filepath.Join(root, filepath.FromSlash(rel)), nil, parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("canary: %w", err)
		}
		for _, group := range f.Comments {
			for _, c := range group.List {
				if match := wantComment.FindStringSubmatch(c.Text); match != nil {
					for _, code := range strings.Fields(match[1]) {
						want[key{rel, fset.PositionFor(c.Pos(), false).Line, code}] = true
					}
				}
			}
		}
	}
	if len(want) == 0 {
		return nil, fmt.Errorf("canary %s has no \"// want PHInnn\" comments", canary)
	}
	var rest []diagnostic
	got := map[key]bool{}
	var problems []string
	for _, d := range diags {
		if d.dir() != canary {
			rest = append(rest, d)
			continue
		}
		k := key{d.file, d.line, d.code}
		got[k] = true
		if !want[k] {
			problems = append(problems, "  unexpected: "+d.String())
		}
	}
	for k := range want {
		if !got[k] {
			problems = append(problems, fmt.Sprintf("  missing: %s:%d %s", k.file, k.line, k.code))
		}
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		return nil, fmt.Errorf("canary mismatch: the checker did not run to completion, was not given ./%s, or no longer detects these:\n%s", canary, strings.Join(problems, "\n"))
	}
	return rest, nil
}
