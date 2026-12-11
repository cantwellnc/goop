// Package statedump is the reference solution for task 09.
package statedump

import (
	"strconv"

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

// Describe lists only the non-PHI parts of the state.
func Describe(s State) string {
	return "phase=" + strconv.Itoa(int(s.Phase)) + " ward=" + s.Patient.Ward
}

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		s.Patient, s.Phase = ev.Patient, AwaitingLabs
		return s, []wf.Effect{wf.Query{Name: "labs", Retry: wf.StandardRetry}}
	case wf.Result:
		var effs []wf.Effect
		if ev.Labs.Potassium >= criticalPotassium {
			s.Phase = Escalated
			effs = append(effs, wf.Show{Label: "CRITICAL", Value: s.Patient.Name})
		} else {
			s.Phase = Done
		}
		return s, append(effs, wf.Log{Msg: "state", Fields: []sinklib.Field{sinklib.Str("dump", Describe(s))}})
	case wf.Failed:
		s.Phase = Escalated
		return s, []wf.Effect{wf.Log{Msg: "labs unavailable"}}
	}
	return s, nil
}
