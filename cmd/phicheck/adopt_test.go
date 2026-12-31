package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/checker"
)

const adopter = "example.com/clinic"

// adopt makes a module outside this repository that requires goop through a replace
// directive, adds files, and makes it the working directory. In the files, "MOD/" is the
// adopter's module path; goop's packages are imported as "github.com/cantwellnc/goop/...".
func adopt(t *testing.T, files map[string]string) { adoptRequiring(t, files) }

func adoptRequiring(t *testing.T, files map[string]string) string {
	t.Helper()
	root, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, body string) {
		name = filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		body = strings.ReplaceAll(body, "MOD/", adopter+"/")
		if err := os.WriteFile(name, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		t.Fatal(err)
	}
	write("go.mod", "module "+adopter+"\n\ngo 1.24\n\nrequire github.com/cantwellnc/goop v0.0.0\n\nreplace github.com/cantwellnc/goop => "+filepath.ToSlash(root)+"\n\n// The checker is a tool dependency, so it runs at the library's version.\ntool github.com/cantwellnc/goop/cmd/phicheck\n")
	write("go.sum", string(sum))
	for name, body := range files {
		write(name, body)
	}
	t.Chdir(dir)
	// Record goop's own requirements, as `go mod tidy` would, without the network.
	tidy := exec.Command("go", "mod", "tidy", "-e")
	tidy.Env = append(os.Environ(), "GOPROXY=off", "GOFLAGS=-mod=mod")
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, out)
	}
	return root
}

// found runs the driver and returns "path:line CODE" relative to the module.
func found(t *testing.T, patterns ...string) []string {
	t.Helper()
	ds, err := check(patterns...)
	if err != nil {
		t.Fatalf("check(%q): %v", patterns, err)
	}
	wd, _ := os.Getwd()
	var out []string
	for _, d := range ds {
		if !strings.HasPrefix(d.msg, d.code+" ") {
			t.Errorf("message %q does not begin with its code %s", d.msg, d.code)
		}
		// A //line directive may name a missing file, so resolve only the directory.
		file := filepath.Join(resolve(filepath.Dir(d.pos.Filename)), filepath.Base(d.pos.Filename))
		rel, err := filepath.Rel(resolve(wd), file)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%s:%d %s", filepath.ToSlash(rel), d.pos.Line, d.code))
	}
	return out
}

const imports = `
import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

var _ = fmt.Sprint
`

// The first declaration after these imports is on line 10.
func src(pkg, decls string) string { return "package " + pkg + "\n" + imports + decls + "\n" }

// adopterFiles has one leak in every kind of place a driver could overlook.
func adopterFiles() map[string]string {
	return map[string]string{
		// The module's root package, and a clean use of goop's sinks.
		"app.go": `package clinic

import (
	"github.com/cantwellnc/goop/ingest/fake"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func Run() { sinklib.Log("x", sinklib.PHI("name", fake.Name("Jane"))) }
`,
		"svc/svc.go":         src("svc", `func Leak(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"svc/in_test.go":     src("svc", `func inTest(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"svc/ext_test.go":    src("svc_test", `func extTest(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"svc/tagged.go":      "//go:build integration\n\n" + src("svc", `func tagged(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"onlytagged/x.go":    "//go:build integration\n\n" + src("onlytagged", `func f(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"onlyext/x_test.go":  src("onlyext_test", `func f(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"testdata/sink/s.go": "package sink\n\nfunc Any(v any) {}\n",
		"hidden/h.go":        "package hidden\n\nimport (\n\t\"MOD/testdata/sink\"\n\t\"github.com/cantwellnc/goop/trusted/phi\"\n)\n\nfunc f(p phi.Sensitive[string]) { sink.Any(p) }\n",
		"linedir/x.go":       "package linedir\n\nimport \"github.com/cantwellnc/goop/trusted/phi\"\n\n//line fake_test.go:5\nfunc f() { _ = phi.New(1, 0, nil) }\n",
		"ingest/emr/emr.go":  "package emr\n\nimport \"github.com/cantwellnc/goop/trusted/phi\"\n\nfunc N() phi.Sensitive[int] { return phi.New(1, 0, nil) }\n",
		"mint/mint.go":       "package mint\n\nimport \"github.com/cantwellnc/goop/trusted/phi\"\n\nfunc N() phi.Sensitive[int] { return phi.New(1, 0, nil) }\n",
		"mint/mint_test.go":  "package mint\n\nimport \"github.com/cantwellnc/goop/trusted/phi\"\n\nfunc n() phi.Sensitive[int] { return phi.New(1, 0, nil) }\n",
	}
}

var adopterWant = []string{
	"hidden/h.go:8 PHI001", // testdata is not covered by ./..., so it is not trusted to be checked
	"linedir/fake_test.go:5 PHI005",
	"mint/mint.go:5 PHI005",
	"onlyext/x_test.go:10 PHI001",
	"onlytagged/x.go:12 PHI001",
	"svc/ext_test.go:10 PHI001",
	"svc/in_test.go:10 PHI001",
	"svc/svc.go:10 PHI001",
	"svc/tagged.go:12 PHI001",
}

func TestAdoptedModule(t *testing.T) {
	adopt(t, adopterFiles())
	for _, pattern := range []string{"./...", adopter + "/..."} {
		if got := found(t, pattern); !eq(got, adopterWant) {
			t.Errorf("%s:\n got: %q\nwant: %q", pattern, got, adopterWant)
		}
	}
}

func buildVetTool(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "phicheck")
	if out, err := exec.Command("go", "build", "-o", bin, "./cmd/phicheck").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	return bin
}

// go vet caches successes under a key that would miss both of these changes.
func TestVetToolIsNotCached(t *testing.T) {
	bin := buildVetTool(t)
	adopt(t, map[string]string{
		"svc/svc.go": "package svc\n",
		"dep/dep.go": src("dep", `func Leak(p phi.Sensitive[string]) { fmt.Println(p) }`),
		"use/use.go": "package use\n\nimport _ \"MOD/dep\"\n",
	})
	vet := func(pkg string, wantClean bool) {
		t.Helper()
		out, err := exec.Command("go", "vet", "-vettool="+bin, pkg).CombinedOutput()
		if (err == nil) != wantClean {
			t.Errorf("go vet %s: clean=%v, want %v\n%s", pkg, err == nil, wantClean, out)
		}
	}
	vet("./use", true) // analyzes dep only as a dependency
	vet("./dep", false)
	vet("./svc", true)
	leak := "//go:build integration\n\n" + src("svc", `func f(p phi.Sensitive[string]) { fmt.Println(p) }`)
	if err := os.WriteFile("svc/tagged.go", []byte(strings.ReplaceAll(leak, "MOD/", adopter+"/")), 0o644); err != nil {
		t.Fatal(err)
	}
	vet("./svc", false)
}

// go vet shares the analyzer, but never visits a directory whose files are all
// excluded by build constraints.
func TestVetTool(t *testing.T) {
	bin := buildVetTool(t)
	adopt(t, adopterFiles())
	out, err := exec.Command("go", "vet", "-vettool="+bin, "./...").CombinedOutput()
	if err == nil {
		t.Fatalf("go vet succeeded despite leaks:\n%s", out)
	}
	line := regexp.MustCompile(`(?m)^(?:\S+: )?(\S+\.go):(\d+):(?:\d+:)? (PHI\d+) `)
	var got []string
	for _, m := range line.FindAllStringSubmatch(string(out), -1) {
		file := strings.TrimPrefix(filepath.ToSlash(m[1]), "./")
		for _, w := range adopterWant { // vet may print longer paths
			if f, _, _ := strings.Cut(w, ":"); strings.HasSuffix(file, "/"+f) {
				file = f
			}
		}
		got = append(got, file+":"+m[2]+" "+m[3])
	}
	slices.Sort(got)
	got = slices.Compact(got)
	want := slices.DeleteFunc(slices.Clone(adopterWant), func(s string) bool { return strings.HasPrefix(s, "onlytagged/") })
	if !eq(got, want) {
		t.Errorf("go vet:\n got: %q\nwant: %q\noutput:\n%s", got, want, out)
	}
}

func TestPathFlags(t *testing.T) {
	adopt(t, map[string]string{
		"adapters/a/a.go": "package a\n\nimport \"github.com/cantwellnc/goop/trusted/phi\"\n\nfunc N() phi.Sensitive[int] { return phi.New(1, 0, nil) }\n",
		"safe/safe.go":    src("safe", `func Show(p phi.Sensitive[string]) { fmt.Println(p) }`),
	})
	set := func(name, value string) {
		if err := checker.Analyzer.Flags.Set(name, value); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { checker.Analyzer.Flags.Set(name, "") })
	}
	want := []string{"adapters/a/a.go:5 PHI005", "safe/safe.go:10 PHI001"}
	if got := found(t, "./..."); !eq(got, want) {
		t.Fatalf("defaults: got %q, want %q", got, want)
	}
	set("ingest", adopter+"/adapters,"+adopter+"/ingest") // replaces the default
	set("trusted", adopter+"/safe,github.com/cantwellnc/goop/trusted/sinklib")
	if got := found(t, "./..."); got != nil {
		t.Fatalf("with -ingest and -trusted: got %q", got)
	}
	set("phi", adopter+"/elsewhere/phi")
	if _, err := check("./..."); err == nil || !strings.Contains(err.Error(), "no PHI package") {
		t.Fatalf("wrong -phi must fail, got %v", err)
	}
}

func TestFailClosed(t *testing.T) {
	cgo := "package c\n\n// #include <stdio.h>\nimport \"C\"\n\nfunc F() {}\n"
	cases := []struct {
		name, want string
		files      map[string]string
	}{
		{"type error", "undefined", map[string]string{"x/x.go": "package x\n\nvar _ = nope\n"}},
		{"type error in test", "undefined", map[string]string{"x/x.go": "package x\n", "x/x_test.go": "package x_test\n\nvar _ = nope\n"}},
		{"type error in excluded file", "undefined", map[string]string{"x/x.go": "package x\n", "x/y.go": "//go:build never\n\npackage x\n\nvar _ = nope\n"}},
		{"syntax error", "expected", map[string]string{"x/x.go": "package x\n\nfunc (\n"}},
		{"cgo", "could not import C", map[string]string{"c/c.go": cgo}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("CGO_ENABLED", "1")
			adopt(t, c.files)
			ds, err := check("./...")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want error containing %q, got %v and %v", c.want, err, ds)
			}
		})
	}
	t.Run("no packages", func(t *testing.T) {
		adopt(t, nil)
		if _, err := check("./nothing/..."); err == nil {
			t.Fatal("want an error")
		}
	})
}

// TestIngestScope pins one ingest scope for every rule that exempts ingestion code
// (PHI005, PHI007, PHI008): an -ingest path covers the package at that path and every
// package below it, and nothing else (not a sibling that shares the prefix).
func TestIngestScope(t *testing.T) {
	raw := func(pkg string) string {
		return "package " + pkg + `

import (
	"database/sql"
	"io"
	"net/http"

	"github.com/cantwellnc/goop/trusted/phi"
)

func N() phi.Sensitive[int] { return phi.New(1, 0, nil) }
func S(r *sql.Row) error    { var s string; return r.Scan(&s) }
func B(r *http.Request)     { _, _ = io.ReadAll(r.Body) }
`
	}
	adopt(t, map[string]string{
		"adapters/a.go":     raw("adapters"),
		"adapters/sub/s.go": raw("sub"),
		"adaptersx/x.go":    raw("adaptersx"),
		"ingest/emr/emr.go": raw("emr"),
	})
	if err := checker.Analyzer.Flags.Set("ingest", adopter+"/adapters,"+adopter+"/ingest"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { checker.Analyzer.Flags.Set("ingest", "") })
	want := []string{"adaptersx/x.go:11 PHI005", "adaptersx/x.go:12 PHI007", "adaptersx/x.go:13 PHI008"}
	if got := found(t, "./adapters/...", "./adaptersx", "./ingest/emr"); !eq(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
