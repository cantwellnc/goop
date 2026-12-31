package genericfn

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func Show[T fmt.Stringer](x T) { fmt.Println(x) } // want PHI001
func Any[T any](x T)           { _ = x }
func Many[T any](xs ...T)      { _ = xs }

func a(p P) { Show(p.N) }   // want PHI002
func b(p P) { Any(p) }      // want PHI002
func c(p P) { Many(p, p) }  // want PHI002 PHI002
func d(p P) { Any[any](p) } // want PHI002
