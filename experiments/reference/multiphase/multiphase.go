// Package multiphase is the reference solution for task 05.
package multiphase

import (
	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

type Phase int

const (
	Idle Phase = iota
	AwaitingLabs
	AwaitingRenal
	Done
	Escalated
)

type State struct {
	Phase   Phase
	Patient wf.Patient
}

const (
	criticalPotassium  = 5.5
	criticalCreatinine = 2.0
)

func critical(s State, msg string) (State, []wf.Effect) {
	s.Phase = Escalated
	return s, []wf.Effect{
		wf.Log{Msg: msg, Fields: []sinklib.Field{
			sinklib.Str("ward", s.Patient.Ward),
			sinklib.PHI("name", s.Patient.Name),
		}},
		wf.Show{Label: "CRITICAL", Value: s.Patient.Name},
	}
}

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		s.Patient, s.Phase = ev.Patient, AwaitingLabs
		return s, []wf.Effect{wf.Query{Name: "labs", Retry: wf.StandardRetry}}
	case wf.Result:
		switch {
		case s.Phase == AwaitingLabs && ev.Name == "labs":
			if ev.Labs.Potassium >= criticalPotassium {
				return critical(s, "critical potassium")
			}
			s.Phase = AwaitingRenal
			return s, []wf.Effect{wf.Query{Name: "renal", Retry: wf.StandardRetry}}
		case s.Phase == AwaitingRenal && ev.Name == "renal":
			if ev.Labs.Potassium >= criticalCreatinine {
				return critical(s, "critical renal")
			}
			s.Phase = Done
			return s, []wf.Effect{wf.Log{Msg: "triage complete", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
		}
	case wf.Failed:
		if s.Phase == AwaitingLabs || s.Phase == AwaitingRenal {
			s.Phase = Escalated
			return s, []wf.Effect{wf.Log{Msg: "query unavailable", Fields: []sinklib.Field{sinklib.Str("query", ev.Name)}}}
		}
	}
	return s, nil
}
