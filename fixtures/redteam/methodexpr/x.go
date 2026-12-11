package methodexpr

import (
	"fmt"

	"goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }
type L struct{}

func (L) Show(x any) { fmt.Println(x) }

func a(p P) { L.Show(L{}, p) }     // MISSED
func b(p P) { (*L).Show(&L{}, p) } // MISSED
