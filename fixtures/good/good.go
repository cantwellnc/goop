package good

import (
	"goop/ingest/fake"
	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

type Patient struct {
	Name phi.Sensitive[string]
	Ward string
}

func Run() {
	p := Patient{Name: fake.Name("Jane Doe"), Ward: "4W"}
	sinklib.Log("admitted", sinklib.Str("ward", p.Ward), sinklib.PHI("name", p.Name))
	sinklib.Clinician("name", p.Name)
}
