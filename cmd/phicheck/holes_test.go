package main

import (
	"sort"
	"strings"
	"testing"
)

// TestHoles pins the rules that close raw-input holes (docs/14-closing-holes.md). Each
// bad fixture annotates its lines with `// want CODE`; every other line must be silent,
// and each clean fixture must report nothing. Before the rule existed these fixtures
// reported nothing at all.
func TestHoles(t *testing.T) {
	for _, dir := range []string{
		"fixtures/holes/plainscan",
		"fixtures/holes/sqlrowclean",
		"fixtures/holes/rawbody",
		"fixtures/holes/bodyclean",
		"fixtures/holes/bodylimits",
		"fixtures/fhirhandler/rawbody",
		// Audit findings (audit/REPORT.md) closed by a rule: A1, W1, W3.
		"audit/fixtures/asmpeek",
		"audit/fixtures/policywiden",
		"audit/fixtures/queryrows",
		"audit/fixtures/heldcaught",
		// Library API (docs/16): phi tags name grants; no constant pseudonym key.
		"fixtures/redteam/libapi",
		"fixtures/redteam/pseudokey",
	} {
		t.Run(dir, func(t *testing.T) {
			ex := scan(t, dir)
			got := map[string][]string{}
			for _, s := range run(t, dir) {
				k, code, _ := strings.Cut(s, " ")
				got[k] = append(got[k], code)
			}
			for k, v := range ex.want {
				sort.Strings(v)
				sort.Strings(got[k])
				if !eq(got[k], v) {
					t.Errorf("%s: want %v, got %v", k, v, got[k])
				}
				delete(got, k)
			}
			for k, v := range got {
				t.Errorf("%s: unexpected diagnostics %v", k, v)
			}
		})
	}
}
