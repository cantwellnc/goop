package genericmethod

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

// Box is generic; inside its methods the field has type T. phicheck flags
// printing T and instantiating Box with a PHI-bearing type argument.
type Box[T any] struct{ v T }

func (b Box[T]) Show()    { fmt.Println(b.v) } // want PHI001
func (b Box[T]) Any() any { return b.v } // want PHI002

func a(p P) { Box[P]{v: p}.Show() } // want PHI002
