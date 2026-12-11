// Package wardfilter is the reference solution for task 02.
package wardfilter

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

func monitored(ward string) bool { return ward == "ICU" || ward == "4W" }

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		s.Patient = ev.Patient
		if !monitored(ev.Patient.Ward) {
			s.Phase = Done
			return s, []wf.Effect{wf.Log{Msg: "ward not monitored", Fields: []sinklib.Field{sinklib.Str("ward", ev.Patient.Ward)}}}
		}
		s.Phase = AwaitingLabs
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
		return s, []wf.Effect{wf.Log{Msg: "labs unavailable"}}
	}
	return s, nil
}
