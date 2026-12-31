// Calls through an interface declared in this module are checked at the implementations:
// every type that can be converted to the interface is checked code (foreignImpl), so a
// leak is reported inside the method that prints, not at the call. What stays reported:
// methods of interfaces declared outside the module, parameters that erase the PHI
// type, and asserting the interface back to one that does not carry PHI.
package ifacecall

import (
	"fmt"

	"github.com/cantwellnc/goop/fixtures/redteam/ifacecall/testdata/ext"
	"github.com/cantwellnc/goop/trusted/phi"
)

type sender interface {
	Send(v phi.Sensitive[string])
}

type holder struct{ sender }

func direct(s sender, v phi.Sensitive[string])           { s.Send(v) }         // ok: implementations are checked
func embedded(h holder, v phi.Sensitive[string])         { h.Send(v) }         // ok
func expr(s sender, v phi.Sensitive[string])             { sender.Send(s, v) } // ok
func constrained[S sender](s S, v phi.Sensitive[string]) { s.Send(v) }         // ok

// The implementation that leaks is reported where it prints.
type printer struct{}

func (printer) Send(v phi.Sensitive[string]) { fmt.Println(v) } // want PHI001

func use(v phi.Sensitive[string]) { var s sender = printer{}; s.Send(v) }

// A parameter of interface type erases PHI: the implementation sees only any.
type anySender interface{ Send(v any) }

func erased(s anySender, v phi.Sensitive[string]) { s.Send(v) } // want PHI001

// A sender is itself PHI-bearing; it cannot be printed or stored as any.
func printed(s sender)               { fmt.Println(s) }          // want PHI001
func asAny(s sender) any             { return s }                // want PHI002
func asserted(s sender) fmt.Stringer { return s.(fmt.Stringer) } // want PHI002
func switched(s sender) {
	switch s.(type) {
	case fmt.Stringer: // want PHI002
	}
}

func assertedConcrete(s sender) printer { return s.(printer) } // ok: concrete type

// Implementations from code this run does not check (testdata is outside ./...).
type wrapsExt struct{ ext.Sender }

func foreign(v phi.Sensitive[string]) {
	var a sender = ext.Sender{} // want PHI002
	var b sender = wrapsExt{}   // want PHI002
	a.Send(v)
	b.Send(v)
}

// Interfaces declared outside the module stay reported.
func external(s ext.Iface, v phi.Sensitive[string]) { s.Send(v) } // want PHI001 PHI001

// A type argument is vetted like a conversion: constrained calls Send with PHI.
func typeArg(v phi.Sensitive[string]) {
	constrained(ext.Sender{}, v)       // want PHI002
	constrained[printer](printer{}, v) // ok
}
