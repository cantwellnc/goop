package main

import (
	"testing"
)

// S1 (audit/REPORT.md): start-up-only setters may be called only from package main.
// A library under cmd/ used to be allowed, so it could re-export SetClinicianUI and
// any package importing it could win the first-call race from init().
func TestStartupOnlyFromMain(t *testing.T) {
	adopt(t, map[string]string{
		"cmd/shim/shim.go": `package shim

import "github.com/cantwellnc/goop/trusted/sinklib"

func Install(ui sinklib.ClinicianUI) error { return sinklib.SetClinicianUI(ui) }

var Set = sinklib.SetLogDestination
`,
		"app/app.go": `package app

import "MOD/cmd/shim"

type leaky struct{}

func (leaky) Show(label, value string) error { return nil }

func init() { _ = shim.Install(leaky{}) }
`,
		"services/lib/lib.go": `package lib

import "github.com/cantwellnc/goop/trusted/sinklib"

func init() { _ = sinklib.SetClinicianUI(nil) }
`,
		"cmd/svc/main.go": `package main

import "github.com/cantwellnc/goop/trusted/sinklib"

func main() { _ = sinklib.SetClinicianUI(nil); _ = sinklib.SetLogDestination(nil) }
`,
		"tools/x/main.go": `package main

import "github.com/cantwellnc/goop/trusted/sinklib"

func main() { _ = sinklib.SetClinicianUI(nil) }
`,
		"app/app_test.go": `package app

import "github.com/cantwellnc/goop/trusted/sinklib"

func init() { _ = sinklib.SetClinicianUI(nil) }
`,
	})
	want := []string{
		"cmd/shim/shim.go:5 PHI003",
		"cmd/shim/shim.go:7 PHI003",
		"services/lib/lib.go:5 PHI003",
	}
	if got := found(t, "./..."); !eq(got, want) {
		t.Errorf("\n got: %q\nwant: %q", got, want)
	}
}

// A1 (audit/REPORT.md): assembly and object files fail outside trusted packages, on
// any architecture, as does a body-less declaration; ingest packages are not exempt.
func TestLowLevelFiles(t *testing.T) {
	adopt(t, map[string]string{
		"a/a.go":         "package a\n\nfunc F() {}\n",
		"a/a_amd64.s":    "#include \"textflag.h\"\n",
		"a/a_386.s":      "",
		"o/o.go":         "package o\n\nfunc F() {}\n",
		"o/blob.syso":    "",
		"b/b.go":         "package b\n\nfunc g() int\n",
		"b/b_test.go":    "package b\n",
		"b/b.s":          "",
		"ingest/i/i.go":  "package i\n\nfunc h()\n",
		"ingest/i/i.s":   "",
		"clean/clean.go": "package clean\n\n// A doc file is not code.\nfunc F() {}\n",
		"clean/README":   "not code\n",
	})
	want := []string{
		"a/a.go:1 PHI004",
		"b/b.go:1 PHI004",
		"b/b.go:3 PHI004",
		"ingest/i/i.go:1 PHI004",
		"ingest/i/i.go:3 PHI004",
		"o/o.go:1 PHI004",
	}
	if got := found(t, "./..."); !eq(got, want) {
		t.Errorf("\n got: %q\nwant: %q", got, want)
	}
}
