package methodvalue

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }
type L struct{}

func (L) Show(x any) { fmt.Println(x) }

func a(p P) { f := fmt.Println; f(p) }       // want PHI001
func b(p P) { f := L{}.Show; f(p) }          // want PHI001
func c(p P) { f := fmt.Fprintln; f(nil, p) } // want PHI001
func d(p P) { g := fmt.Sprint; _ = g(p.N) }  // want PHI001
func e(p P) { fmt.Println((fmt.Sprint)(p)) } // want PHI001
