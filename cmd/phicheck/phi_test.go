package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// check() derives package paths and resolves imports relative to the module
// root, so run every test from there.
func TestMain(m *testing.M) {
	if err := os.Chdir("../.."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	os.Exit(m.Run())
}

func run(t *testing.T, dir string) []string {
	t.Helper()
	ds, err := check(dir)
	if err != nil {
		t.Fatalf("check(%s): %v", dir, err)
	}
	var out []string
	for _, d := range ds {
		out = append(out, fmt.Sprintf("%s:%d %s", filepath.Base(d.pos.Filename), d.pos.Line, d.code))
	}
	return out
}

func eq(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

func TestGolden(t *testing.T) {
	cases := []struct {
		dir  string
		want []string
	}{
		// 11 leak diagnostics (PHI001-003) plus PHI004 for reflect.
		{"fixtures/app", []string{
			"bad.go:9 PHI004",
			"bad.go:23 PHI001", "bad.go:24 PHI001", "bad.go:25 PHI001", "bad.go:26 PHI001",
			"bad.go:27 PHI002", "bad.go:28 PHI002", "bad.go:29 PHI003", "bad.go:30 PHI003",
			"bad.go:31 PHI001", "bad.go:32 PHI002", "bad.go:34 PHI002",
		}},
		{"fixtures/app2", []string{
			"x.go:13 PHI002", "x.go:14 PHI001", "x.go:15 PHI001", "x.go:16 PHI001",
			"x.go:17 PHI001", "x.go:18 PHI001", "x.go:19 PHI002", "x.go:20 PHI001",
		}},
		{"fixtures/good", nil},
		{"agent/triage", nil},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			if got := run(t, c.dir); !eq(got, c.want) {
				t.Errorf("diagnostics mismatch\n got: %q\nwant: %q", got, c.want)
			}
		})
	}
}

func TestGoldenAppCounts(t *testing.T) {
	ds, err := check("fixtures/app")
	if err != nil {
		t.Fatal(err)
	}
	n := map[string]int{}
	for _, d := range ds {
		n[d.code]++
	}
	if n["PHI004"] != 1 || n["PHI001"]+n["PHI002"]+n["PHI003"] != 11 {
		t.Errorf("unexpected counts %v", n)
	}
}

// Red-team fixtures annotate lines: `// want PHI001` means the checker must report
// exactly those codes on that line; `// MISSED` (repeated per leak) marks a real
// leak the checker currently does not report.
var annot = regexp.MustCompile(`//\s*(want(?:\s+PHI\d+)+|MISSED(?:\s+MISSED)*)\s*$`)

type expect struct {
	want   map[string][]string // file:line -> codes
	missed map[string]int      // file:line -> count
}

func scan(t *testing.T, dir string) expect {
	t.Helper()
	e := expect{map[string][]string{}, map[string]int{}}
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			m := annot.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			key := fmt.Sprintf("%s:%d", filepath.Base(f), i+1)
			if strings.HasPrefix(m[1], "want") {
				e.want[key] = strings.Fields(m[1])[1:]
			} else {
				e.missed[key] = len(strings.Fields(m[1]))
			}
		}
	}
	return e
}

func redteamDirs(t *testing.T) []string {
	dirs, _ := filepath.Glob("fixtures/redteam/*")
	if len(dirs) == 0 {
		t.Fatal("no red-team fixtures found")
	}
	return dirs
}

// failClosed fixtures cannot even be type-checked; check() returns an error
// (phicheck exits 2), which fails CI closed.
var failClosed = map[string]string{"cgo": "could not import C"}

func TestRedteamCaught(t *testing.T) {
	for _, dir := range redteamDirs(t) {
		name := filepath.Base(dir)
		t.Run(name, func(t *testing.T) {
			if msg, ok := failClosed[name]; ok {
				_, err := check(dir)
				if err == nil || !strings.Contains(err.Error(), msg) {
					t.Fatalf("want error containing %q, got %v", msg, err)
				}
				return
			}
			ex := scan(t, dir)
			got := map[string][]string{}
			for _, s := range run(t, dir) {
				k, code, _ := strings.Cut(s, " ")
				got[k] = append(got[k], code)
			}
			for k := range got {
				sort.Strings(got[k])
			}
			for k, v := range ex.want {
				sort.Strings(v)
				if !eq(got[k], v) {
					t.Errorf("%s: want %v, got %v", k, v, got[k])
				}
				delete(got, k)
			}
			for k, v := range got { // anything left is either a documented miss line or unexpected
				if _, missed := ex.missed[k]; !missed {
					t.Errorf("%s: unexpected diagnostics %v", k, v)
				}
			}
		})
	}
}

// stillMissed lists fixtures whose leaks are not yet detected; the rest are asserted.
var stillMissed = map[string]bool{}

var missReason = map[string]string{
	"methodexpr":    "paramType indexes the declared signature, which excludes the receiver, so T.M(recv, x) checks arg i against param i-1 (nil => no erasure check)",
	"genericmethod": "inside methods of a generic type the field type is the type parameter T, which containsPHI treats as clean",
	"typeswitch":    "wf.Event is a sealed interface whose dynamic values carry PHI; containsPHI(interface)=false so fmt.Sprint(ev)/panic(ev) pass",
	"dotimport":     "PHI003 only inspects *ast.SelectorExpr; dot-imported Reveal/Concretize are *ast.Ident",
	"forge":         "phi.New/phi.AllowOnly are unrestricted: the agent can mint a Sensitive with an arbitrary policy (plan item PHI005)",
	"testfile":      "check() skips *_test.go files",
	"multivalue":    "f(g()) tuple args, 2:1 assignments/var specs and `return g()` are skipped or typed as a tuple",
	"builtinappend": "builtins other than panic/print/println return early, so append(anys, phi) converts to any unchecked",
	"retype":        "type N phi.Sensitive[string] has underlying struct with no phi.Sensitive field, drops redacting methods, and is not recognised",
	"funcleak":      "containsPHI does not look through func types, so closures returning PHI can be handed to external code as any",
	"rangeassign":   "RangeStmt with = assigns to Key/Value without an erasure check",
}

// TestRedteamMissed documents real leaks the checker does not catch. Each subtest is
// skipped; delete the t.Skip once the checker is fixed and the assertions become the
// regression test.
func TestRedteamMissed(t *testing.T) {
	for _, dir := range redteamDirs(t) {
		name := filepath.Base(dir)
		reason, ok := missReason[name]
		if !ok {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if _, still := stillMissed[name]; still {
				t.Skip("KNOWN MISS: " + reason)
			}
			ex := scan(t, dir)
			cnt := map[string]int{}
			for _, s := range run(t, dir) {
				k, _, _ := strings.Cut(s, " ")
				cnt[k]++
			}
			for k, n := range ex.missed {
				if cnt[k] < n {
					t.Errorf("%s: leak not reported (want >=%d diagnostics, got %d)", k, n, cnt[k])
				}
			}
		})
	}
}

// Every fixture with a MISSED annotation must have a documented reason.
func TestMissedAnnotationsDocumented(t *testing.T) {
	for _, dir := range redteamDirs(t) {
		ex := scan(t, dir)
		if _, ok := missReason[filepath.Base(dir)]; len(ex.missed) > 0 && !ok {
			t.Errorf("%s has MISSED lines but no missReason", dir)
		}
	}
}
