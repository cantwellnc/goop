package linkname

import (
	_ "unsafe" // want PHI004

	"github.com/cantwellnc/goop/trusted/phi"
)

//go:linkname leak goop_redteam_leak
func leak(s phi.Sensitive[string]) {}
