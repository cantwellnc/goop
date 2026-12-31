package fhir

import "goop/trusted/phi"

// The types below declare only the elements the journey logic needs. Anything
// else the server sends (names, free text, notes, result values) is discarded
// by the decoder and never held by this service. They are decoded with
// phi.DecodeJSON, which seals every Sensitive field under its phi tag.

// Reference points at a resource other than a patient ("Encounter/e1"). Those
// are resource IDs, which this service handles in plain text.
type Reference struct {
	Reference string `json:"reference"`
}

// PatientRef is a reference to a Patient ("Patient/p1"). It identifies the
// patient, so it is sealed. The tag spells out grant.Served (the reference is
// returned by the API to its authenticated callers): TestPatientTagIsServed
// keeps the two in step.
type PatientRef struct {
	Reference phi.Sensitive[string] `json:"reference" phi:"clinician-ui,database,api-response"`
}

// Coding is a code from a code system.
type Coding struct {
	Code string `json:"code"`
}

// CodeableConcept is a set of codings.
type CodeableConcept struct {
	Coding []Coding `json:"coding"`
}

// Participant is an Appointment participant. Actor is zero unless the
// participant is a patient.
type Participant struct {
	Actor PatientRef `json:"actor"`
}

// Appointment is a FHIR R4 Appointment.
type Appointment struct {
	ID          string        `json:"id"`
	Status      string        `json:"status"`
	Start       string        `json:"start"`
	BasedOn     []Reference   `json:"basedOn"`
	Participant []Participant `json:"participant"`
}

// Encounter is a FHIR R4 Encounter.
type Encounter struct {
	ID          string      `json:"id"`
	Status      string      `json:"status"`
	Subject     PatientRef  `json:"subject"`
	Appointment []Reference `json:"appointment"`
}

// ServiceRequest is a FHIR R4 ServiceRequest (an order).
type ServiceRequest struct {
	ID        string            `json:"id"`
	Status    string            `json:"status"`
	Category  []CodeableConcept `json:"category"`
	Subject   PatientRef        `json:"subject"`
	Encounter Reference         `json:"encounter"`
}

// DiagnosticReport is a FHIR R4 DiagnosticReport.
type DiagnosticReport struct {
	ID      string      `json:"id"`
	Status  string      `json:"status"`
	Subject PatientRef  `json:"subject"`
	BasedOn []Reference `json:"basedOn"`
}

// Procedure is a FHIR R4 Procedure.
type Procedure struct {
	ID      string      `json:"id"`
	Status  string      `json:"status"`
	Subject PatientRef  `json:"subject"`
	BasedOn []Reference `json:"basedOn"`
}

// Snapshot is one consistent poll of the server.
type Snapshot struct {
	Appointments      []Appointment
	Encounters        []Encounter
	ServiceRequests   []ServiceRequest
	DiagnosticReports []DiagnosticReport
	Procedures        []Procedure
}

// PseudonymOf returns the keyed pseudonym of a plain resource reference such as
// "Appointment/a1", for logs. phi.Pseudonym takes only a Sensitive, and only
// ingestion code may make one; the value made here admits no sink.
func PseudonymOf(resource string) (string, error) {
	return phi.Pseudonym(phi.New(resource, "", nil))
}
