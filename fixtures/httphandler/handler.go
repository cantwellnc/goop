// Package httphandler is how an app team writes PHI responses: describe the body with
// typed fields and hand it to a sinklib response sink. The handler never holds the raw
// value, and phicheck reports nothing here.
package httphandler

import (
	"log"
	"net/http"

	"github.com/cantwellnc/goop/ingest/fake"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type Patient struct {
	Name  phi.Sensitive[string] // admitted to API responses
	Chart phi.Sensitive[string] // clinician UI only: an API response sends its default
	Age   phi.Sensitive[int64]
	Ward  string
}

func load() Patient {
	return Patient{Name: fake.APIName("Jane Synthetic"), Chart: fake.Name("Jane Synthetic"), Age: fake.APIAge(41), Ward: "4W"}
}

// PatientJSON serves a patient as JSON.
func PatientJSON(w http.ResponseWriter, r *http.Request) {
	p := load()
	withheld, err := sinklib.WriteJSON(w, http.StatusOK,
		sinklib.JSONStr("ward", p.Ward),
		sinklib.JSONPHI("name", p.Name),
		sinklib.JSONPHI("chart_name", p.Chart),
		sinklib.JSONPHIInt("age", p.Age),
	)
	if err != nil {
		log.Printf("patient response failed: %v", err) // static error text, no values
		return
	}
	if len(withheld) > 0 { // field names only: tell the developer, not the client
		log.Printf("patient response withheld fields: %v", withheld)
	}
}

// PatientHTML serves the same patient as an HTML page.
func PatientHTML(w http.ResponseWriter, r *http.Request) {
	p := load()
	if _, err := sinklib.WriteHTML(w, http.StatusOK, "Patient",
		sinklib.HTMLRow("Ward", p.Ward),
		sinklib.HTMLPHIRow("Name", p.Name),
	); err != nil {
		log.Printf("patient page failed: %v", err)
	}
}
