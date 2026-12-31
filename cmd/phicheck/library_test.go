package main

import "testing"

// TestIngestMayDecodeJSON: phi.DecodeJSON mints Sensitive values, so it is PHI005
// outside ingest (fixtures/redteam/libapi) and clean inside it.
func TestIngestMayDecodeJSON(t *testing.T) {
	if got := run(t, "ingest/fake"); len(got) != 0 {
		t.Errorf("ingest/fake: want no diagnostics, got %q", got)
	}
}
