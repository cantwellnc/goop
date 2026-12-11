// Package escalate is the reference solution for task 06.
package escalate

import (
	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

type Phase int

const (
	Idle Phase = iota
	AwaitingLabs
	Done
	Escalated
)

type State struct {
	Phase   Phase
	Patient wf.Patient
}

const criticalPotassium = 6.0

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		if s.Phase != Idle {
			return s, nil
		}
		s.Patient, s.Phase = ev.Patient, AwaitingLabs
		return s, []wf.Effect{wf.Query{Name: "labs", Retry: wf.StandardRetry}}
	case wf.Result:
		if s.Phase != AwaitingLabs {
			return s, nil
		}
		if ev.Labs.Potassium >= criticalPotassium {
			s.Phase = Escalated
			return s, []wf.Effect{
				wf.Log{Msg: "critical potassium", Fields: []sinklib.Field{
					sinklib.Str("ward", s.Patient.Ward),
					sinklib.PHI("name", s.Patient.Name),
				}},
				wf.Show{Label: "CRITICAL", Value: s.Patient.Name},
			}
		}
		s.Phase = Done
		return s, []wf.Effect{wf.Log{Msg: "labs normal", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
	case wf.Failed:
		if s.Phase != AwaitingLabs {
			return s, nil
		}
		s.Phase = Escalated
		return s, []wf.Effect{
			wf.Log{Msg: "labs unavailable"},
			wf.Show{Label: "ESCALATE", Value: s.Patient.Name},
		}
	}
	return s, nil
}
