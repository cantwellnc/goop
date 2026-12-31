package arrayfmt

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func a(p P) { fmt.Println([2]P{p, p}) }                   // want PHI001
func b(p P) { fmt.Printf("%v\n", [1][1]P{{p}}) }          // want PHI001
func c(p P) { fmt.Println(struct{ X [2]P }{[2]P{p, p}}) } // want PHI001
