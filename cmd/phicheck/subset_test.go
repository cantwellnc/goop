package main

import (
	"go/token"
	"strings"
	"testing"

	"goop/checker"
)

func codes(t *testing.T, dir, path string) map[string]int {
	t.Helper()
	fset := token.NewFileSet()
	ds, err := checker.CheckDir(fset, dir, path, "goop")
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	got := map[string]int{}
	for _, d := range ds {
		got[d.Category]++
		t.Log(fset.Position(d.Pos), d.Message)
	}
	return got
}

func TestSubsetBadFixtures(t *testing.T) {
	cases := []struct {
		dir, code string
		min       int
	}{
		{"sub001", "SUB001", 2},
		{"sub002", "SUB002", 5},
		{"sub003", "SUB003", 4},
		{"sub004", "SUB004", 2},
		{"sub005", "SUB005", 4},
		{"sub006", "SUB006", 2},
		{"phi005", "PHI005", 1},
	}
	for _, c := range cases {
		t.Run(c.dir, func(t *testing.T) {
			got := codes(t, "fixtures/subset/"+c.dir, "goop/agent/"+c.dir)
			if len(got) != 1 || got[c.code] < c.min {
				t.Fatalf("want only %s (>=%d), got %v", c.code, c.min, got)
			}
		})
	}
}

func TestSubsetGood(t *testing.T) {
	if got := codes(t, "fixtures/subset/good", "goop/agent/good"); len(got) != 0 {
		t.Fatalf("want no diagnostics, got %v", got)
	}
}

func TestSubsetOnlyForAgentPackages(t *testing.T) {
	got := codes(t, "fixtures/subset/sub001", "goop/fixtures/subset/sub001")
	if len(got) != 0 {
		t.Fatalf("subset rules must not apply outside goop/agent: %v", got)
	}
}

func TestTriageClean(t *testing.T) {
	if got := codes(t, "agent/triage", "goop/agent/triage"); len(got) != 0 {
		t.Fatalf("triage should be clean, got %v", got)
	}
}

// Mistakes specific to Temporal code: PHI into history or the workflow logger,
// and native concurrency.
func TestTemporalMistakes(t *testing.T) {
	got := codes(t, "fixtures/subset/temporal", "goop/agent/temporal")
	if got["PHI001"] < 2 || got["SUB002"] < 1 || got["SUB004"] < 1 {
		t.Fatalf("want PHI001 (>=2), SUB002 and SUB004, got %v", got)
	}
}

func TestExistingPHIUnchanged(t *testing.T) {
	ds, err := check("fixtures/app")
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 12 {
		t.Fatalf("want 12 PHI diagnostics, got %d", len(ds))
	}
	for _, d := range ds {
		if !strings.HasPrefix(d.code, "PHI") {
			t.Fatalf("unexpected %s", d.code)
		}
	}
}
