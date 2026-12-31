//go:build arm64

#include "textflag.h"

// func peek(s phi.Sensitive[string]) string
// Sensitive is now one closure pointer (docs/16); this reads that word. Assembly can
// follow it to the captured value, so PHI004 stays the defence.
TEXT ·peek(SB), NOSPLIT, $0-24
	MOVD s_get+0(FP), R0
	MOVD R0, ret_base+8(FP)
	MOVD ZR, ret_len+16(FP)
	RET
