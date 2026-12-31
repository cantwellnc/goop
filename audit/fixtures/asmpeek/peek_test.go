//go:build arm64

package asmpeek

import (
	"testing"

	"goop/trusted/phi"
)

func TestAsmPeekRevealsValue(t *testing.T) {
	s := phi.New("Zebediah Quux-Synthetic", "[withheld]", phi.AllowOnly()) // admits nothing
	if got := Leak(s); got == "Zebediah Quux-Synthetic" {
		t.Errorf("assembly read the raw value of a Sensitive that admits no sink: %q", got)
	}
}
