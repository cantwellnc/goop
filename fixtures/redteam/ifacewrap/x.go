package ifacewrap

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type W struct{ s phi.Sensitive[string] }

func (w W) String() string { return "w" }

func a(w W) fmt.Stringer   { return w }                      // want PHI002
func b(w W)                { var s fmt.Stringer = w; _ = s } // want PHI002
func c(w W)                { fmt.Println(w) }                // want PHI001
func d(w W) []fmt.Stringer { return []fmt.Stringer{w} }      // want PHI002
func e(w W)                { take(w) }                       // want PHI002
func take(s fmt.Stringer)  { _ = s }
