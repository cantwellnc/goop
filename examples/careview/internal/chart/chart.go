// Package chart holds careview's domain types. Identifying and clinical fields are
// phi.Sensitive, so the types cannot be printed or handed to untrusted code with
// their values.
package chart

import (
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Patient is one row of the patient list. ID is an opaque identifier, safe in URLs;
// the MRN is not.
type Patient struct {
	ID   string
	Ward string
	Name phi.Sensitive[string]
	MRN  phi.Sensitive[string]
	DOB  phi.Sensitive[string]
}

// Note is a free-text clinical note on a patient's chart.
type Note struct {
	ID        string
	PatientID string
	Author    string // clinician id from the bearer token
	Category  string
	Text      phi.Sensitive[string]
	CreatedAt time.Time
}

// Categories are the note categories a client may choose.
var Categories = map[string]bool{
	"progress":  true,
	"nursing":   true,
	"discharge": true,
}
