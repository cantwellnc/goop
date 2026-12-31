package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// serviceFiles is a service that adopts goop as a dependency: it imports goop's
// trusted/phi, trusted/sinklib and ingest/fake, keeps its own adapters under
// internal/adapters (named in phicheck.json), and has one clean and one leaking package
// of each kind. It also carries a copy of trusted/sinklib with a Reveal helper added
// (trial mutant 43): that copy is not goop's, so it is checked like any other code.
func serviceFiles() map[string]string {
	return map[string]string{
		"phicheck.json": `{"ingest": ["internal/adapters"]}`,
		"internal/adapters/ehr/ehr.go": `package ehr

import (
	"errors"
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

var ErrNotFound = errors.New("ehr: patient not found")

func Fetch(status int, raw string) (phi.Sensitive[string], error) {
	if status == 404 {
		return phi.Sensitive[string]{}, ErrNotFound
	}
	if status != 200 {
		return phi.Sensitive[string]{}, fmt.Errorf("ehr: unexpected status %d", status)
	}
	return phi.New(raw, "", phi.AllowOnly(phi.SinkClinicianUI)), nil
}
`,
		"internal/adapters/leaky/leaky.go": `package leaky

import (
	"fmt"
	"log/slog"

	"github.com/cantwellnc/goop/trusted/phi"
)

func Fetch(next, raw string) (phi.Sensitive[string], error) {
	slog.Debug("fetching", "next", next)
	if raw == "" {
		return phi.Sensitive[string]{}, fmt.Errorf("bad reference %q", raw)
	}
	return phi.New(raw, "", phi.AllowOnly(phi.SinkClinicianUI)), nil
}
`,
		"good/good.go": `package good

import (
	"log/slog"
	"net/http"

	"MOD/internal/adapters/ehr"
	"github.com/cantwellnc/goop/ingest/fake"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func Show(w http.ResponseWriter, r *http.Request) {
	p, err := ehr.Fetch(200, "Jane")
	if err != nil {
		slog.Info("fetch failed", "route", r.Pattern, "err", err)
		return
	}
	sinklib.Log("shown", sinklib.PHI("name", p), sinklib.PHI("fake", fake.Name("x")))
}
`,
		"bad/bad.go": `package bad

import (
	"fmt"
	"log"
	"net/http"

	"MOD/internal/adapters/ehr"
	"MOD/trusted/sinklib"
	"github.com/cantwellnc/goop/trusted/phi"
)

func Show(w http.ResponseWriter, r *http.Request) {
	log.Printf("request %s", r.URL)
	p, _ := ehr.Fetch(200, "Jane")
	fmt.Println(p)
	fmt.Println(sinklib.Raw(p))
	_ = phi.New("x", "", nil)
}
`,
		// A service-local copy of trusted/sinklib, edited by an agent.
		"trusted/sinklib/reveal.go": `package sinklib

import "github.com/cantwellnc/goop/trusted/phi"

func Raw(s phi.Sensitive[string]) string { return phi.Reveal(s) }
`,
	}
}

var serviceWant = []string{
	"bad/bad.go:14 PHI010",
	"bad/bad.go:16 PHI001",
	"bad/bad.go:18 PHI005",
	"internal/adapters/leaky/leaky.go:11 PHI009",
	"internal/adapters/leaky/leaky.go:13 PHI009",
	"trusted/sinklib/reveal.go:5 PHI003",
}

// TestDependencyAdoption is the end-to-end adoption path: a module outside this tree
// requires goop through a replace directive, builds phicheck from goop at the version it
// requires (a tool dependency), and gets the same results standalone and under go vet.
func TestDependencyAdoption(t *testing.T) {
	adoptRequiring(t, serviceFiles())
	bin := filepath.Join(t.TempDir(), "phicheck")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/cantwellnc/goop/cmd/phicheck").CombinedOutput(); err != nil {
		t.Fatalf("building phicheck from the service module: %v\n%s", err, out)
	}
	line := regexp.MustCompile(`(?m)^(?:\S+: )?(?:\./)?(\S+\.go):(\d+):(?:\d+:)? (PHI\d+) `)
	parse := func(out []byte) []string {
		var got []string
		wd, _ := os.Getwd()
		for _, m := range line.FindAllStringSubmatch(string(out), -1) {
			file := m[1]
			if rel, err := filepath.Rel(resolve(wd), resolve(filepath.Dir(file))); err == nil && filepath.IsAbs(file) {
				file = filepath.Join(rel, filepath.Base(file))
			}
			got = append(got, filepath.ToSlash(file)+":"+m[2]+" "+m[3])
		}
		slices.Sort(got)
		return slices.Compact(got)
	}

	out, err := exec.Command(bin, "./...").CombinedOutput()
	if code := exitCode(err); code != 1 {
		t.Fatalf("phicheck ./...: exit %d, want 1\n%s", code, out)
	}
	if got := parse(out); !eq(got, serviceWant) {
		t.Errorf("phicheck:\n got: %q\nwant: %q\noutput:\n%s", got, serviceWant, out)
	}
	for _, clean := range []string{"./good", "./internal/adapters/ehr"} {
		if out, err := exec.Command(bin, clean).CombinedOutput(); err != nil {
			t.Errorf("phicheck %s: %v\n%s", clean, err, out)
		}
	}

	out, err = exec.Command("go", "vet", "-vettool="+bin, "./...").CombinedOutput()
	if err == nil {
		t.Fatalf("go vet succeeded despite leaks:\n%s", out)
	}
	if got := parse(out); !eq(got, serviceWant) {
		t.Errorf("go vet:\n got: %q\nwant: %q\noutput:\n%s", got, serviceWant, out)
	}
	if out, err := exec.Command("go", "vet", "-vettool="+bin, "./good", "./internal/adapters/ehr").CombinedOutput(); err != nil {
		t.Errorf("go vet on the clean packages: %v\n%s", err, out)
	}

	// Without phicheck.json the adapters are not ingestion code, so minting there is PHI005.
	if err := os.Remove("phicheck.json"); err != nil {
		t.Fatal(err)
	}
	out, _ = exec.Command(bin, "./internal/adapters/ehr").CombinedOutput()
	if !strings.Contains(string(out), "PHI005") {
		t.Errorf("without phicheck.json the adapter should not be ingestion code:\n%s", out)
	}
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode()
	}
	return -1
}
