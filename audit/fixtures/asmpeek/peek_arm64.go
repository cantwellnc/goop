//go:build arm64

// A1: no banned import, no PHI-typed value reaches an untrusted callee that the checker
// can see: peek is a local function whose body is assembly. phicheck used to exit 0; it
// now reports the .s file and the body-less declaration (PHI004).
package asmpeek

import "goop/trusted/phi"

// peek returns Sensitive.v by reading the argument words directly. Layout of
// phi.Sensitive[string]: v (ptr,len) def (ptr,len) allow (ptr) = 40 bytes; result at 40.
func peek(s phi.Sensitive[string]) string // want PHI004

func Leak(s phi.Sensitive[string]) string { return peek(s) }
