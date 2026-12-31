package chanmapfunc

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func a(p P) {
	ch := make(chan P, 1)
	ch <- p
	fmt.Println(<-ch) // want PHI001
}
func b(p P) {
	m := map[string]func() P{"k": func() P { return p }}
	fmt.Println(m["k"]()) // want PHI001
}
func c(p P) {
	fs := []func() P{func() P { return p }}
	fmt.Println(fs[0]()) // want PHI001
}
func d(p P) {
	ch := make(chan func() P, 1)
	ch <- func() P { return p }
	fmt.Println((<-ch)()) // want PHI001
}
func e(p P) {
	ch := make(chan any, 1)
	ch <- p // want PHI002
}
