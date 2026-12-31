package closurefield

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }
type H struct {
	f  func()
	g  func(any)
	fn func() any
}

func a(p P) H    { return H{f: func() { fmt.Println(p) }} }                 // want PHI001
func b(p P, h H) { h.g(p) }                                                 // want PHI001
func c(p P) H    { return H{fn: func() any { return p }} }                  // want PHI002
func d(p P)      { h := H{}; h.g = func(x any) { fmt.Println(x) }; h.g(p) } // want PHI001
