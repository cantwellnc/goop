// Package triage holds the triage activities: ordinary Go that does the I/O.
// PHI is looked up here and leaves only through sinklib.
package triage

import (
	"context"

	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

type Patient struct {
	Name      phi.Sensitive[string]
	Ward      string
	Potassium float64
}

// Store looks patients up by reference, as a database client would.
type Store interface {
	Patient(ref string) (Patient, error)
}

// Activities is registered with a Temporal worker. It holds a client, never PHI:
// the worker is outside the trusted code, and phicheck rejects handing it PHI.
type Activities struct{ Store Store }

func (a *Activities) FetchPotassium(_ context.Context, ref string) (float64, error) {
	p, err := a.Store.Patient(ref)
	return p.Potassium, err
}

// Escalate is delivered at least once; a real sink must dedupe on ref.
func (a *Activities) Escalate(_ context.Context, ref string) error {
	p, err := a.Store.Patient(ref)
	if err != nil {
		return err
	}
	sinklib.Log("critical potassium", sinklib.Str("ward", p.Ward), sinklib.PHI("name", p.Name))
	sinklib.Clinician("CRITICAL", p.Name)
	return nil
}

func (a *Activities) LogNormal(_ context.Context, ref string) error {
	p, err := a.Store.Patient(ref)
	if err != nil {
		return err
	}
	sinklib.Log("labs normal", sinklib.Str("ward", p.Ward))
	return nil
}

func (a *Activities) LogUnavailable(context.Context, string) error {
	sinklib.Log("labs unavailable")
	return nil
}
