// Attempts phicheck must report. Each line is annotated with the code expected.
package heldcaught

import (
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func attempts(p fhir.Patient, db sinklib.DB, a sinklib.Arg, j sinklib.JSONField, h sinklib.HTMLItem) {
	fmt.Println(p)                                       // want PHI001
	fmt.Println(p.Names[0].Family)                       // want PHI001
	_ = phi.Concretize(p.BirthDate, phi.SinkClinicianUI) // want PHI003
	_ = phi.Admits(p.BirthDate, phi.SinkLog)             // want PHI003
	_ = phi.Reveal(p.BirthDate)                          // want PHI003
	_ = phi.New("x", "y", nil)                           // want PHI005
	_ = phi.AllowOnly(phi.SinkLog)                       // want PHI005
	f := phi.Concretize[string]                          // want PHI003
	_ = f
	_ = sinklib.SetClinicianUI(nil) // want PHI003
	fmt.Println(a, j, h)            // want PHI001 PHI001 PHI001
	var v atomic.Value
	v.Store(p)                                                                         // want PHI001
	sort.Slice(p.Names, func(i, k int) bool { fmt.Println(p.Names[i]); return false }) // want PHI001
	var x any = a                                                                      // want PHI002
	_ = x
	_ = sqlrow.Query
}
