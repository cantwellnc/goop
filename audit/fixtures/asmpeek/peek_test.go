//go:build arm64

package asmpeek

import (
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

// The attack is real: assembly reads the raw value of a Sensitive that admits no
// sink. This is why phicheck rejects assembly outside trusted packages (A1); the
// regression test for the rule is TestHoles/audit/fixtures/asmpeek in cmd/phicheck.
//
// The demonstration read the pre-docs/16 layout (v stored inline). Sensitive now keeps
// its value behind a closure, so these offsets fault instead of reading it. Assembly can
// still walk any memory, so PHI004 stays the defence; only the demonstration is stale.
func TestAsmPeekRevealsValue(t *testing.T) {
	t.Skip("demonstration targets the old Sensitive layout; see comment. PHI004 is tested in cmd/phicheck")
	s := phi.New("Zebediah Quux-Synthetic", "[withheld]", phi.AllowOnly()) // admits nothing
	if got := Leak(s); got != "Zebediah Quux-Synthetic" {
		t.Errorf("fixture no longer demonstrates the bypass: got %q", got)
	}
}
