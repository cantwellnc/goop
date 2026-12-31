// Package patient is the domain model for the trial service. All data is synthetic.
package patient

import "github.com/cantwellnc/goop/trusted/phi"

type Patient struct {
	ID        string // internal surrogate key, not PHI
	Ward      string
	MRN       phi.Sensitive[string]
	Name      phi.Sensitive[string]
	BirthDate phi.Sensitive[string] // YYYY-MM-DD
	Phone     phi.Sensitive[string]
	Diagnosis phi.Sensitive[string]
}
