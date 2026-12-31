package fake

import "github.com/cantwellnc/goop/trusted/phi"

// Visit is a JSON body an adapter decodes straight into Sensitive fields. The phi
// tag on each field names its grant (clinician-only, stored, served); phi:"-" admits none.
type Visit struct {
	ID     string                  `json:"id"`
	Name   phi.Sensitive[string]   `json:"name" phi:"served"`
	MRN    phi.Sensitive[string]   `json:"mrn" phi:"stored"`
	Age    phi.Sensitive[int64]    `json:"age" phi:"served"`
	Notes  []phi.Sensitive[string] `json:"notes" phi:"-"`
	Status string                  `json:"status"`
}

// DecodeVisit decodes one Visit. Its errors never quote the body.
func DecodeVisit(body []byte) (Visit, error) {
	var v Visit
	err := phi.DecodeJSON(body, &v)
	return v, err
}
