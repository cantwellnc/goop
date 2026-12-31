// Application code may compare and pseudonymize PHI, but may not decode JSON into
// it (that mints policies) or choose the pseudonym key (start-up only).
package libapi

import "github.com/cantwellnc/goop/trusted/phi"

type body struct {
	Name phi.Sensitive[string] `json:"name" phi:"served"`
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

// phi tags name a reviewed grant. A sink name, a list of sinks or a typo is PHI005.
type tags struct {
	A phi.Sensitive[string] `json:"a" phi:"served"`
	B phi.Sensitive[string] `json:"b" phi:"-"`
	C phi.Sensitive[string] `json:"c" phi:"log"`                       // want PHI005
	D phi.Sensitive[string] `json:"d" phi:"clinician-ui,api-response"` // want PHI005
	E phi.Sensitive[string] `json:"e" phi:"serve"`                     // want PHI005
	F string                `json:"f"`
}
