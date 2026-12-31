package multivalue

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func pair() (P, error)  { return P{}, nil }
func two() (P, P)       { return P{}, P{} }
func fwd() (any, error) { return pair() } // MISSED

func a()    { fmt.Println(pair()) }                      // MISSED
func b()    { var x any; x, _ = pair(); fmt.Println(x) } // MISSED
func c()    { var x, y any = two(); _, _ = x, y }        // MISSED
func d(p P) { var x any = p; _ = x }                     // want PHI002
