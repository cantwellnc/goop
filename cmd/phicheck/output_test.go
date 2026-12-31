package main

import (
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/checker"
)

// TestIngestOutput pins PHI009 and PHI010 (checker/output.go). fixtures/ingestout is
// checked as an ingestion path, the way a service's phicheck.json would name its
// adapters; fixtures/requestout is ordinary application code. Lines marked
// `// want CODE` must report exactly those codes and every other line nothing.
func TestIngestOutput(t *testing.T) {
	if err := checker.Analyzer.Flags.Set("ingest", "github.com/cantwellnc/goop/ingest,github.com/cantwellnc/goop/fixtures/ingestout"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { checker.Analyzer.Flags.Set("ingest", "") })
	for _, dir := range []string{
		"fixtures/ingestout/bad",
		"fixtures/ingestout/good",
		"fixtures/requestout/bad",
		"fixtures/requestout/good",
		"ingest/fhir", // goop's own adapters already follow the rule
		"ingest/sqlrow",
	} {
		t.Run(dir, func(t *testing.T) { wantAnnotated(t, dir) })
	}
}

func wantAnnotated(t *testing.T, dir string) {
	t.Helper()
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
}

func TestFormatVerbs(t *testing.T) {
	// formatVerbs is unexported in checker; exercise it through a fixture-free check of
	// the %T allowance instead: %T of a non-constant string is allowed, %s is not.
	adoptRequiring(t, map[string]string{
		"ingest/a/a.go": "package a\n\nimport \"fmt\"\n\nfunc F(s string) error { return fmt.Errorf(\"%T %5.2f %*d %% %s\", s, 1.0, 3, 4, s) }\n",
	})
	if got, want := found(t, "./..."), []string{"ingest/a/a.go:5 PHI009"}; !eq(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestGoopConstant: checker.Goop must be this module's path, or no service would see
// goop's trusted packages as trusted.
func TestGoopConstant(t *testing.T) {
	b, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	first, _, _ := strings.Cut(string(b), "\n")
	if got := strings.TrimSpace(strings.TrimPrefix(first, "module")); got != checker.Goop {
		t.Fatalf("go.mod declares module %q, checker.Goop is %q", got, checker.Goop)
	}
}

// A phicheck.json the checker cannot read exactly fails the run instead of being ignored.
func TestConfigFile(t *testing.T) {
	for name, body := range map[string]string{
		"unknown key": `{"ingest": ["a"], "trusted": ["b"]}`,
		"escape":      `{"ingest": ["../other"]}`,
		"no list":     `{}`,
		"syntax":      `{"ingest": [`,
	} {
		t.Run(name, func(t *testing.T) {
			adoptRequiring(t, map[string]string{"phicheck.json": body, "a/a.go": "package a\n"})
			if _, err := check("./..."); err == nil || !strings.Contains(err.Error(), "phicheck.json") {
				t.Fatalf("want an error naming phicheck.json, got %v", err)
			}
		})
	}
}
