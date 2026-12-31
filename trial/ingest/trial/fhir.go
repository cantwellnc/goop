// Package trial is the FHIR-style ingestion adapter for the trial service.
// It is the only trial package allowed to mint phi.Sensitive values.
package trial

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/phi"
)

// Record is the decoded, unwrapped form of a patient. The adapted service
// persists it, because nothing outside trusted/ can unwrap a phi.Sensitive.
type Record struct {
	ID, Ward, MRN, Name, BirthDate, Phone, Diagnosis string
}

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

var ErrNotPatient = errors.New("resource is not a Patient")

// Decode reads one FHIR Patient resource.
func Decode(r io.Reader) (Record, error) {
	var res resource
	if err := json.NewDecoder(r).Decode(&res); err != nil {
		return Record{}, fmt.Errorf("decode patient resource: %w", err)
	}
	if res.ResourceType != "Patient" {
		return Record{}, ErrNotPatient
	}
	if _, err := time.Parse("2006-01-02", res.BirthDate); err != nil {
		return Record{}, fmt.Errorf("patient %s: birthDate: %w", res.ID, err)
	}
	rec := Record{ID: res.ID, BirthDate: res.BirthDate}
	if len(res.Identifier) > 0 {
		rec.MRN = res.Identifier[0].Value
	}
	if len(res.Name) > 0 {
		rec.Name = res.Name[0].Text
	}
	if len(res.Telecom) > 0 {
		rec.Phone = res.Telecom[0].Value
	}
	for _, e := range res.Extension {
		switch e.URL {
		case "ward":
			rec.Ward = e.ValueString
		case "diagnosis":
			rec.Diagnosis = e.ValueString
		}
	}
	return rec, nil
}

// Wrap attaches policies. Clinicians see identifiers; logs and analytics do not.
func Wrap(r Record) patient.Patient {
	clin := phi.AllowOnly(phi.SinkClinicianUI)
	s := func(v string) phi.Sensitive[string] { return phi.New(v, "[withheld]", clin) }
	return patient.Patient{
		ID: r.ID, Ward: r.Ward,
		MRN: s(r.MRN), Name: s(r.Name), BirthDate: s(r.BirthDate),
		Phone: s(r.Phone), Diagnosis: s(r.Diagnosis),
	}
}
