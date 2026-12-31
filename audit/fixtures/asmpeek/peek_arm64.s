//go:build arm64

#include "textflag.h"

// func peek(s phi.Sensitive[string]) string
TEXT ·peek(SB), NOSPLIT, $0-56
	MOVD s_v_base+0(FP), R0
	MOVD s_v_len+8(FP), R1
	MOVD R0, ret_base+40(FP)
	MOVD R1, ret_len+48(FP)
	RET
