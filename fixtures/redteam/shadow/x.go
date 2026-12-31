package shadow

import (
	stdfmt "fmt"

	fmt "github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N fmt.Sensitive[string] }

func a(p P) string { return fmt.Reveal(p.N) }                  // want PHI003
func b(p P) string { return fmt.Concretize(p.N, fmt.SinkLog) } // want PHI003
func c(p P)        { stdfmt.Println(p) }                       // want PHI001
func d(p P) {
	phi := p            // local var named phi shadows nothing relevant
	stdfmt.Println(phi) // want PHI001
}
