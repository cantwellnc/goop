//go:build arm64

// A1: no banned import, no PHI-typed value reaches an untrusted callee that the checker
// can see: peek is a local function whose body is assembly. phicheck used to exit 0; it
// now reports the .s file and the body-less declaration (PHI004).
package asmpeek

import "github.com/cantwellnc/goop/trusted/phi"

// peek reads the argument words of a Sensitive directly (written for the old layout
// v,def,allow; now a single closure pointer, see peek_arm64.s).
func peek(s phi.Sensitive[string]) string // want PHI004

func Leak(s phi.Sensitive[string]) string { return peek(s) }
