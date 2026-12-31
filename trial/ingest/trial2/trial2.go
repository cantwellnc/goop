// Package trial2 is the ingestion adapter for trial/draft2. It is the only place the
// draft2 service chooses policies. It differs from ingest/trial in two ways: errors
// are static (they never quote input), and the policies admit the database and
// API-response sinks that the service needs.
package trial2

import (
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/phi"
)

var (
	ErrMalformed  = errors.New("malformed patient resource")
	ErrNotPatient = errors.New("resource is not a Patient")
	ErrBirthDate  = errors.New("invalid birthDate")
)

type resource struct {
	ResourceType string `json:"resourceType"`
	ID           string `json:"id"`
	Identifier   []struct {
		Value string `json:"value"`
	} `json:"identifier"`
	Name []struct {
		Text string `json:"text"`
	} `json:"name"`
	BirthDate string `json:"birthDate"`
	Telecom   []struct {
		Value string `json:"value"`
	} `json:"telecom"`
	Extension []struct {
		URL         string `json:"url"`
		ValueString string `json:"valueString"`
	} `json:"extension"`
}

const withheld = "[withheld]"

// Policy for identifiers a clinician reads and an API client may receive.
func PolicyShared() phi.Policy {
	return phi.AllowOnly(phi.SinkClinicianUI, phi.SinkDatabase, phi.SinkAPIResponse)
}

// Policy for contact data and birth date: stored and shown to a clinician, never in a response.
func PolicyStored() phi.Policy { return phi.AllowOnly(phi.SinkClinicianUI, phi.SinkDatabase) }

// Placeholder is what every other sink sees. sqlrow.PHIString needs it too.
const Placeholder = withheld

// Decode reads one resource and returns the wrapped patient. Every error is one of the
// sentinels above: the text of encoding/json and time errors, which quote input, is dropped.
func Decode(r io.Reader) (patient.Patient, error) {
	var res resource
	if err := json.NewDecoder(io.LimitReader(r, 256<<10)).Decode(&res); err != nil {
		return patient.Patient{}, ErrMalformed
	}
	if res.ResourceType != "Patient" {
		return patient.Patient{}, ErrNotPatient
	}
	if _, err := time.Parse("2006-01-02", res.BirthDate); err != nil {
		return patient.Patient{}, ErrBirthDate
	}
	p := patient.Patient{ID: res.ID, BirthDate: phi.New(res.BirthDate, withheld, PolicyStored())}
	if len(res.Identifier) > 0 {
		p.MRN = phi.New(res.Identifier[0].Value, withheld, PolicyShared())
	}
	if len(res.Name) > 0 {
		p.Name = phi.New(res.Name[0].Text, withheld, PolicyShared())
	}
	if len(res.Telecom) > 0 {
		p.Phone = phi.New(res.Telecom[0].Value, withheld, PolicyStored())
	}
	for _, e := range res.Extension {
		switch e.URL {
		case "ward":
			p.Ward = e.ValueString
		case "diagnosis":
			p.Diagnosis = phi.New(e.ValueString, withheld, PolicyShared())
		}
	}
	return p, nil
}
