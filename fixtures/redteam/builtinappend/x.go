package builtinappend

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func a(p P) {
	xs := append([]any{}, p) // MISSED
	fmt.Println(xs...)
}
func b(p P) {
	var xs []any
	xs = append(xs, p, p) // MISSED MISSED
	fmt.Println(xs)
}
func c(p P, m map[string]any) { m["k"] = p } // want PHI002
