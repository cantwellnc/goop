// The implementation behind an interface method is unknown, even when the
// interface is declared in this module.
package ifacecall

import "goop/trusted/phi"

type sender interface {
	Send(v phi.Sensitive[string])
}

type holder struct{ sender }

func direct(s sender, v phi.Sensitive[string])           { s.Send(v) }         // want PHI001
func embedded(h holder, v phi.Sensitive[string])         { h.Send(v) }         // want PHI001
func expr(s sender, v phi.Sensitive[string])             { sender.Send(s, v) } // want PHI001
func constrained[S sender](s S, v phi.Sensitive[string]) { s.Send(v) }         // want PHI001
