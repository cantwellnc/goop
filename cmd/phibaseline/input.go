package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	diagLine = regexp.MustCompile(`^(.+?\.go):([1-9][0-9]*):([1-9][0-9]*): (PHI[0-9]{3}) (\S.*)$`)
	// "# pkg" and "# [pkg.test]" or "# pkg [pkg.test]", as printed by go vet.
	pkgHeader = regexp.MustCompile(`^# (\[[^\s\[\]]+\]|[^\s\[\]]+( \[[^\s\[\]]+\])?)$`)
)

type diagnostic struct {
	file      string // module-relative, slash separated
	line, col int
	code, msg string
	decl      string // enclosing declaration, set by resolveDecls
}

func (d diagnostic) dir() string { return path.Dir(d.file) }

func (d diagnostic) key() key { return key{d.file, d.decl, d.code, d.msg} }

func (d diagnostic) String() string {
	return fmt.Sprintf("%s:%d:%d: %s %s", d.file, d.line, d.col, d.code, d.msg)
}

// parseInput accepts diagnostics, package headers and blank lines, and nothing else.
// Identical diagnostics are merged: go vet analyzes a file once per test variant.
func parseInput(input, root string) ([]diagnostic, error) {
	var diags []diagnostic
	var bad []string
	seen := map[diagnostic]bool{}
	for _, line := range strings.Split(input, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" || pkgHeader.MatchString(line) {
			continue
		}
		m := diagLine.FindStringSubmatch(line)
		if m == nil {
			bad = append(bad, "  "+line)
			continue
		}
		file, err := relativize(root, m[1])
		if err != nil {
			bad = append(bad, "  "+line+"\n    ("+err.Error()+")")
			continue
		}
		ln, err1 := strconv.Atoi(m[2])
		col, err2 := strconv.Atoi(m[3])
		if err1 != nil || err2 != nil || strings.Contains(m[5], "\t") {
			bad = append(bad, "  "+line)
			continue
		}
		d := diagnostic{file: file, line: ln, col: col, code: m[4], msg: m[5]}
		if !seen[d] {
			seen[d] = true
			diags = append(diags, d)
		}
	}
	if len(bad) > 0 {
		n := len(bad)
		if n > 20 {
			bad = append(bad[:20], fmt.Sprintf("  ... and %d more", n-20))
		}
		return nil, errors.New(strconv.Itoa(n) + " line(s) of checker output are not diagnostics (type error, crash, or stray output):\n" + strings.Join(bad, "\n"))
	}
	return diags, nil
}

// relativize maps a path printed by the checker (relative to the working directory,
// or absolute) to a module-relative path of an existing file.
func relativize(root, file string) (string, error) {
	abs, err := filepath.Abs(file)
	if err != nil {
		return "", err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", errors.New("no such file; run the checker and phibaseline from the same directory")
	}
	if fi, err := os.Stat(abs); err != nil || !fi.Mode().IsRegular() {
		return "", errors.New("not a regular file")
	}
	rel, err := filepath.Rel(root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("file is outside the module")
	}
	rel = filepath.ToSlash(rel)
	if strings.ContainsAny(rel, "\t\n") {
		return "", errors.New("unsupported character in path")
	}
	return rel, nil
}
