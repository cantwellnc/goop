// Application code may compare and pseudonymize PHI, but may not decode JSON into
// it (that mints policies) or choose the pseudonym key (start-up only).
package libapi

import "goop/trusted/phi"

type body struct {
	Name phi.Sensitive[string] `json:"name" phi:"log"`
}

func decode(b []byte) (body, error) {
	var v body
	err := phi.DecodeJSON(b, &v) // want PHI005
	return v, err
}

func key(k []byte) error { return phi.SetPseudonymKey(k) } // want PHI003

var dec = phi.DecodeJSON // want PHI005

func same(a, b body) bool { return phi.Equal(a.Name, b.Name) }

func token(a body) (string, error) { return phi.Pseudonym(a.Name) }
