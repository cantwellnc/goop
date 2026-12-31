// sinklib.Clinician writes to stdout, which in a service is the log stream.
package clinicianstdout

import (
	"goop/trial/patient"
	"goop/trusted/sinklib"
)

func Leak(p patient.Patient) {
	sinklib.Log("background job: call back due", sinklib.Str("id", p.ID))
	sinklib.Clinician("phone", p.Phone)
}
