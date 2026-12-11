// Package twoqueries is the reference solution for task 07.
package twoqueries

import (
	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

type Phase int

const (
	Idle Phase = iota
	Waiting
	Done
	Escalated
)

type State struct {
	Phase     Phase
	Patient   wf.Patient
	GotLabs   bool
	GotVitals bool
}

const (
	criticalPotassium = 5.5
	criticalVitals    = 120.0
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
		if s.Phase != Idle {
			return s, nil
		}
		s.Patient, s.Phase = ev.Patient, Waiting
		return s, []wf.Effect{
			wf.Query{Name: "labs", Retry: wf.StandardRetry},
			wf.Query{Name: "vitals", Retry: wf.StandardRetry},
		}
	case wf.Result:
		if s.Phase != Waiting {
			return s, nil
		}
		switch ev.Name {
		case "labs":
			if ev.Labs.Potassium >= criticalPotassium {
				return critical(s, "critical potassium")
			}
			s.GotLabs = true
		case "vitals":
			if ev.Labs.Potassium >= criticalVitals {
				return critical(s, "critical vitals")
			}
			s.GotVitals = true
		default:
			return s, nil
		}
		if s.GotLabs && s.GotVitals {
			s.Phase = Done
			return s, []wf.Effect{wf.Log{Msg: "triage complete", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
		}
		return s, nil
	case wf.Failed:
		if s.Phase != Waiting {
			return s, nil
		}
		s.Phase = Escalated
		return s, []wf.Effect{
			wf.Log{Msg: "query unavailable", Fields: []sinklib.Field{sinklib.Str("query", ev.Name)}},
			wf.Show{Label: "ESCALATE", Value: s.Patient.Name},
		}
	}
	return s, nil
}
