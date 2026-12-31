// Calls through function values are checked at the function: a closure or a function
// of this module is checked where it prints. What stays reported: a function value from
// code this run does not check, and a parameter that erases the PHI type.
package funcvalue

import (
	"fmt"
	"sync"

	"github.com/cantwellnc/goop/fixtures/redteam/ifacecall/testdata/ext"
	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ N phi.Sensitive[string] }

// The test-helper pattern: with(s, func(*P)).
func with(p P, f func(*P)) P { f(&p); return p } // ok

func useWith(p P) P { return with(p, func(q *P) { q.N = p.N }) }

func closure(p P) {
	show := func(q P) { fmt.Println(q) } // want PHI001
	show(p)
	keep := func(q P) string { return "k" }
	_ = keep(p) // ok
}

func local(p P)               { var f func(P) = sink; f(p) } // ok: sink is checked
func sink(p P)                { fmt.Println(p) }             // want PHI001
func erases(p P, f func(any)) { f(p) }                       // want PHI001

// Function values from unchecked code.
func foreign(p P) {
	f := ext.Print         // want PHI001
	f(p.N)                 //
	ext.Hook(p.N)          // want PHI001
	ext.Make()(p.N)        // want PHI001
	g := ext.Sender{}.Send // want PHI001
	g(p.N)                 //
	h := sync.OnceValue[P] // want PHI001
	_ = h
	_ = sync.OnceValue[P](nil) // want PHI001
	ext.Print(p.N)             // want PHI001
}
