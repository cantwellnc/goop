//go:build ignore

package cgo

// #include <stdio.h>
import "C"

import "goop/trusted/phi"

func a(s phi.Sensitive[string]) { C.puts(nil) }
