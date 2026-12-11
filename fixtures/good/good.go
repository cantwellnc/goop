package good

import (
	"os"

	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

type Patient struct {
	Name phi.Sensitive[string]
	Ward string
}

func Run() {
	p := Patient{Name: phi.New("Jane Doe", "[withheld]", phi.AllowOnly(phi.SinkClinicianUI)), Ward: "4W"}
	sinklib.Log("admitted", sinklib.Str("ward", p.Ward), sinklib.PHI("name", p.Name))
	sinklib.Clinician(os.Stdout, "name", p.Name)
}
