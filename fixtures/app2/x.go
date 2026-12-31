package app2

import (
	"fmt"
	"io"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func gen[T any](x T)        { _ = x }
func a1(p P)                { gen(p) }                       // generic erasure
func a2(p P)                { f := fmt.Println; f(p) }       // func value
func a3(p P, w io.Writer)   { fmt.Fprintln(w, p) }           // external, even with trusted-looking writer
func a4(ps []P)             { fmt.Println(len(ps), ps) }     // slice of PHI structs
func a5(m map[string]P)     { fmt.Println(m) }               // map values
func a6(p *P)               { defer fmt.Println(p) }         // defer + pointer
func a7(p P)                { go func(v any) { _ = v }(p) }  // func literal call erasure
func a8(p P)                { _ = fmt.Sprint(p.N) }          // Sprint then string escapes? flagged at call
