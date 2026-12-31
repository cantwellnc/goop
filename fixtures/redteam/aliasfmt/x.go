package aliasfmt

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type S = phi.Sensitive[string]
type P struct{ N S }
type Q = P
type Println = func(...any) (int, error)

func a(s S)   { fmt.Println(s) }                    // want PHI001
func b(q Q)   { _ = fmt.Sprint(q) }                 // want PHI001
func c(q Q)   { var f Println = fmt.Println; f(q) } // want PHI001
func d(q []Q) { _ = fmt.Sprint(q) }                 // want PHI001
