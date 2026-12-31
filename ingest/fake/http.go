package fake

import "github.com/cantwellnc/goop/trusted/phi"

// APIName is a patient name an API response may carry. (Name, by contrast, is for
// the clinician UI only, so an API response sends its default.)
func APIName(v string) phi.Sensitive[string] {
	return phi.New(v, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI, phi.SinkAPIResponse))
}

// APIAge is an age an API response may carry.
func APIAge(v int64) phi.Sensitive[int64] {
	return phi.New(v, 0, phi.AllowOnly(phi.SinkAPIResponse))
}
