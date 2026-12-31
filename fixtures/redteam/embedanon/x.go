package embedanon

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type E struct{ phi.Sensitive[string] }

func a(e E)  { fmt.Println(e) }          // want PHI001
func b(e *E) { fmt.Printf("%+v\n", *e) } // want PHI001
