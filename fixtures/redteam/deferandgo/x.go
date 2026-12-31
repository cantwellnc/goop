package deferandgo

import (
	"fmt"
	"log"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func a(p P) { defer fmt.Println(p) }                  // want PHI001
func b(p P) { go log.Println(p) }                     // want PHI001
func c(p P) { defer func() { fmt.Println(p) }() }     // want PHI001
func d(p P) { go func(v any) { _ = v }(p) }           // want PHI002
func e(p P) { defer func(v P) { fmt.Println(v) }(p) } // want PHI001
