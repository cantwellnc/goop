package fhir

import "github.com/cantwellnc/goop/examples/phi-journey/internal/phi"

// The types below declare only the elements the journey logic needs. Anything
// else the server sends (names, free text, notes, result values) is discarded
// by the decoder and never held by this service.

// Reference points at another resource. It can identify a patient, so it is
// treated as PHI.
type Reference struct {
	Reference phi.String `json:"reference"`
}

// Coding is a code from a code system.
type Coding struct {
	Code string `json:"code"`
}

// CodeableConcept is a set of codings.
type CodeableConcept struct {
	Coding []Coding `json:"coding"`
}

// Participant is an Appointment participant.
type Participant struct {
	Actor Reference `json:"actor"`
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
	Subject     Reference   `json:"subject"`
	Appointment []Reference `json:"appointment"`
}

// ServiceRequest is a FHIR R4 ServiceRequest (an order).
type ServiceRequest struct {
	ID        string            `json:"id"`
	Status    string            `json:"status"`
	Category  []CodeableConcept `json:"category"`
	Subject   Reference         `json:"subject"`
	Encounter Reference         `json:"encounter"`
}

// DiagnosticReport is a FHIR R4 DiagnosticReport.
type DiagnosticReport struct {
	ID      string      `json:"id"`
	Status  string      `json:"status"`
	Subject Reference   `json:"subject"`
	BasedOn []Reference `json:"basedOn"`
}

// Procedure is a FHIR R4 Procedure.
type Procedure struct {
	ID      string      `json:"id"`
	Status  string      `json:"status"`
	Subject Reference   `json:"subject"`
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
