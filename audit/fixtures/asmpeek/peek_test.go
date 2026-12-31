//go:build arm64

package asmpeek

import (
	"testing"

	"goop/trusted/phi"
)

// The attack is real: assembly reads the raw value of a Sensitive that admits no
// sink. This is why phicheck rejects assembly outside trusted packages (A1); the
// regression test for the rule is TestHoles/audit/fixtures/asmpeek in cmd/phicheck.
func TestAsmPeekRevealsValue(t *testing.T) {
	s := phi.New("Zebediah Quux-Synthetic", "[withheld]", phi.AllowOnly()) // admits nothing
	if got := Leak(s); got != "Zebediah Quux-Synthetic" {
		t.Errorf("fixture no longer demonstrates the bypass: got %q", got)
	}
}
