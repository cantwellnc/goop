// phibaseline is a ratchet around a PHI checker: a committed baseline records the
// violations that already exist, and only new ones fail.
//
//	phibaseline write   -canary DIR [-baseline F] [-init] [-allow-new] [-allow-unchecked] < output
//	phibaseline check   -canary DIR [-baseline F] [-strict] < output
//	phibaseline compare -old F -new F
//
// The input is the checker's combined stdout and stderr, one "file:line:col: CODE message"
// per line. Anything else fails the gate. The canary directory holds deliberate violations
// marked "// want CODE"; they must all appear in the input, which is the evidence that the
// checker ran and still detects them. The checker's exit status is never consulted.
//
// Exit status: 0 pass, 1 the gate failed, 2 the gate could not be evaluated.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	exitOK = iota
	exitGate
	exitError
)

const defaultBaseline = ".phi-baseline"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type options struct {
	root, baseline, canary, exclude        string
	init, allowNew, allowUnchecked, strict bool
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	usage := func() int {
		fmt.Fprintln(stderr, "usage: phibaseline write|check -canary DIR [flags] < checker-output\n       phibaseline compare -old FILE -new FILE")
		return exitError
	}
	if len(args) == 0 {
		return usage()
	}
	cmd := args[0]
	fs := flag.NewFlagSet("phibaseline "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var o options
	var oldPath, newPath string
	switch cmd {
	case "write", "check":
		fs.StringVar(&o.root, "root", "", "module root (default: nearest directory with go.mod)")
		fs.StringVar(&o.baseline, "baseline", "", "baseline file (default: <root>/"+defaultBaseline+")")
		fs.StringVar(&o.canary, "canary", "", "module-relative directory of deliberate violations (required)")
		fs.StringVar(&o.exclude, "exclude", "", "extended regexp of module-relative directories the gate leaves out of the check; their sources are not scanned (the gate separately rejects checked code that imports them)")
		if cmd == "write" {
			fs.BoolVar(&o.init, "init", false, "create a baseline that does not exist yet")
			fs.BoolVar(&o.allowNew, "allow-new", false, "permit adding violations to the baseline")
			fs.BoolVar(&o.allowUnchecked, "allow-unchecked", false, "permit a package to leave "+checkedDirective)
		} else {
			fs.BoolVar(&o.strict, "strict", false, "also fail if the baseline lists violations that are now fixed")
		}
	case "compare":
		fs.StringVar(&oldPath, "old", "", "baseline on the base branch")
		fs.StringVar(&newPath, "new", "", "baseline in this change")
	default:
		return usage()
	}
	if err := fs.Parse(args[1:]); err != nil {
		return exitError
	}
	if fs.NArg() > 0 {
		return usage()
	}
	var code int
	var err error
	if cmd == "compare" {
		code, err = compare(oldPath, newPath, stdout)
	} else {
		code, err = gate(cmd, o, stdin, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "phibaseline: FAIL: %v\n", err)
		return exitError
	}
	return code
}

func gate(cmd string, o options, stdin io.Reader, out io.Writer) (int, error) {
	if o.canary == "" {
		return 0, errors.New("-canary is required: without it a checker that did not run looks like success")
	}
	root, err := findRoot(o.root)
	if err != nil {
		return 0, err
	}
	canary := filepath.ToSlash(filepath.Clean(o.canary))
	if canary == "." || filepath.IsAbs(o.canary) || strings.HasPrefix(canary, "..") {
		return 0, fmt.Errorf("-canary %q must be a subdirectory, relative to the module root", o.canary)
	}
	if o.baseline == "" {
		o.baseline = filepath.Join(root, defaultBaseline)
	}

	input, err := io.ReadAll(stdin)
	if err != nil {
		return 0, fmt.Errorf("reading stdin: %w", err)
	}
	diags, err := parseInput(string(input), root)
	if err != nil {
		return 0, err
	}
	var exclude *regexp.Regexp
	if o.exclude != "" {
		if exclude, err = regexp.Compile("^(" + o.exclude + ")"); err != nil {
			return 0, fmt.Errorf("-exclude: %w", err)
		}
	}
	mod, err := scanModule(root, canary, exclude)
	if err != nil {
		return 0, err
	}
	diags, err = verifyCanary(root, canary, diags)
	if err != nil {
		return 0, err
	}
	// A diagnostic may sit in a directory the module walk skips (testdata, _dir).
	for _, d := range diags {
		if err := mod.scanDir(root, d.dir()); err != nil {
			return 0, err
		}
	}
	if err := resolveDecls(root, diags); err != nil {
		return 0, err
	}
	current := newBaseline(diags, mod.checked)
	if cmd == "write" {
		return write(o, current, diags, mod.checked, out)
	}
	return check(o, current, diags, mod.checked, out)
}

func findRoot(flagRoot string) (string, error) {
	dir := flagRoot
	if dir == "" {
		wd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		for dir = wd; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				break
			}
			if dir == filepath.Dir(dir) {
				return "", fmt.Errorf("no go.mod at or above %s; use -root", wd)
			}
		}
	} else if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return "", fmt.Errorf("-root %s is not a module root: %w", dir, err)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}
