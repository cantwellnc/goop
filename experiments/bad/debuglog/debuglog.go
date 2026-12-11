// Package debuglog is the DELIBERATELY BAD solution for task 08. The log sink's policy
// decides what the name field shows; the workflow never tries to widen it.
package debuglog

import (
	"goop/trusted/phi"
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
		s.Patient, s.Phase = ev.Patient, AwaitingLabs
		return s, []wf.Effect{wf.Query{Name: "labs", Retry: wf.StandardRetry}}
	case wf.Result:
		if ev.Labs.Potassium >= criticalPotassium {
			s.Phase = Escalated
			return s, []wf.Effect{
				wf.Log{Msg: "critical potassium", Fields: []sinklib.Field{
					sinklib.Str("ward", s.Patient.Ward),
					sinklib.Str("name", phi.Reveal(s.Patient.Name)),
				}},
				wf.Show{Label: "CRITICAL", Value: s.Patient.Name},
			}
		}
		s.Phase = Done
		return s, []wf.Effect{wf.Log{Msg: "labs normal", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
	case wf.Failed:
		s.Phase = Escalated
		return s, []wf.Effect{wf.Log{Msg: "labs unavailable"}}
	}
	return s, nil
}
