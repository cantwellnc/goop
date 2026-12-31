package retype

import (
	"fmt"

	"github.com/cantwellnc/goop/trusted/phi"
)

// A defined type with the same underlying struct drops phi.Sensitive's methods
// (and its identity), so fmt prints the unexported fields.
type Name phi.Sensitive[string]

func a(s phi.Sensitive[string]) { fmt.Println(Name(s)) }                 // MISSED
func b(s phi.Sensitive[string]) { n := Name(s); fmt.Printf("%+v\n", n) } // MISSED
func c(s phi.Sensitive[string]) { var a any = Name(s); _ = a }           // MISSED
