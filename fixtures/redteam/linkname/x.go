package linkname

import (
	_ "unsafe" // want PHI004

	"goop/trusted/phi"
)

//go:linkname leak goop_redteam_leak
func leak(s phi.Sensitive[string]) {}
