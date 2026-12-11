// Fixture: PHI005 (phi.New in an agent package).
package phi005

import "goop/trusted/phi"

func Forge() phi.Sensitive[string] {
	return phi.New("Jane Doe", "[withheld]", nil)
}
