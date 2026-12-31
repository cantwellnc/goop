// Package fake is a stand-in ingestion adapter: the only kind of package (besides
// trusted/) allowed to mint phi.Sensitive values. A real adapter would live here
// per source system (EMR, FHIR) and be CODEOWNERS-protected.
package fake

import "github.com/cantwellnc/goop/trusted/phi"

// Name wraps a patient name so only the clinician UI sees the real value.
func Name(v string) phi.Sensitive[string] {
	return phi.New(v, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI))
}
