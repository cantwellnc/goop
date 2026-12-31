package rangeassign

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

func a(ps []P) {
	var x any
	for _, x = range ps { // MISSED
	}
	fmt.Println(x)
}
func b(ps []P) {
	for _, x := range ps {
		var y any = x // want PHI002
		_ = y
	}
}
