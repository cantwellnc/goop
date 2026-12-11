package interp_test

import (
	"errors"
	"testing"
	"time"

	"goop/agent/triage"
	"goop/trusted/interp"
	"goop/trusted/phi"
	"goop/trusted/wf"
)

type fake struct {
	failFirst int
	k         float64
	calls     []string
}

func (f *fake) Query(_, key string) (wf.Labs, error) {
	f.calls = append(f.calls, key)
	if len(f.calls) <= f.failFirst {
		return wf.Labs{}, errors.New("down")
	}
	return wf.Labs{Potassium: f.k}, nil
}

func start() wf.Start {
	return wf.Start{Patient: wf.Patient{Name: phi.New("Jane Doe", "[withheld]", phi.AllowOnly(phi.SinkClinicianUI)), Ward: "4W"}}
}

func run(f *fake) (triage.State, *interp.Log, error) {
	lg := &interp.Log{}
	s, err := interp.Run(interp.Config{WorkflowID: "w1", MaxSteps: 10, Sleep: func(time.Duration) {}}, triage.Step, triage.State{}, start(), f, lg)
	return s, lg, err
}

func TestCriticalEscalates(t *testing.T) {
	s, _, err := run(&fake{k: 6.5})
	if err != nil || s.Phase != triage.Escalated {
		t.Fatalf("got %v %v", s.Phase, err)
	}
}

func TestRetryThenSuccess(t *testing.T) {
	f := &fake{failFirst: 2, k: 4}
	s, _, _ := run(f)
	if s.Phase != triage.Done || len(f.calls) != 3 {
		t.Fatalf("phase=%v calls=%v", s.Phase, f.calls)
	}
}

func TestRetriesExhaustedFails(t *testing.T) {
	s, _, _ := run(&fake{failFirst: 99})
	if s.Phase != triage.Escalated {
		t.Fatalf("phase=%v", s.Phase)
	}
}

func TestReplayRebuildsState(t *testing.T) {
	s, lg, _ := run(&fake{k: 4})
	if got := interp.Replay(triage.Step, triage.State{}, lg); got.Phase != s.Phase || got.Patient.Ward != s.Patient.Ward {
		t.Fatalf("replay %v != live %v", got, s)
	}
}

func TestBudget(t *testing.T) {
	lg := &interp.Log{}
	_, err := interp.Run(interp.Config{WorkflowID: "w", MaxSteps: 1, Sleep: func(time.Duration) {}}, triage.Step, triage.State{}, start(), &fake{k: 4}, lg)
	if !errors.Is(err, interp.ErrBudget) {
		t.Fatalf("err=%v", err)
	}
}
