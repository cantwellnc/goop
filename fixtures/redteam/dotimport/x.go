package dotimport

import (
	"fmt"

	. "github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N Sensitive[string] }

func a(p P) string { return Reveal(p.N) }              // MISSED
func b(p P) string { return Concretize(p.N, SinkLog) } // MISSED
func c(p P)        { fmt.Println(p) }                  // want PHI001
