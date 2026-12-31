package good

import (
	"github.com/cantwellnc/goop/ingest/fake"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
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
