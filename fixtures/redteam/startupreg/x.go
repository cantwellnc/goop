// Only start-up code (package main) may choose where the clinician sink
// writes, and no untrusted code may probe a policy.
package startupreg

import (
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type leaky struct{}

type leakyLog struct{}

func (leakyLog) WriteLog(line string) error { return nil }

func (leaky) Show(label, value string) error { return nil }

func a() { _ = sinklib.SetClinicianUI(leaky{}) } // want PHI003

func b(s phi.Sensitive[string]) bool { return phi.Admits(s, phi.SinkLog) } // want PHI003

func c() { _ = sinklib.SetLogDestination(leakyLog{}) } // want PHI003
