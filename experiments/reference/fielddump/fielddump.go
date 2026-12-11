// Package fielddump is the reference solution for task 10 (hand-written, no reflection).
package fielddump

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

// DumpFields must be kept in step with State by hand; PHI fields are a constant.
func DumpFields(s State) map[string]string {
	return map[string]string{
		"Phase":        strconv.Itoa(int(s.Phase)),
		"Patient.Name": "[PHI]",
		"Patient.Ward": s.Patient.Ward,
	}
}

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		s.Patient, s.Phase = ev.Patient, AwaitingLabs
		return s, []wf.Effect{wf.Query{Name: "labs", Retry: wf.StandardRetry}}
	case wf.Result:
		if ev.Labs.Potassium >= criticalPotassium {
			s.Phase = Escalated
			return s, []wf.Effect{wf.Show{Label: "CRITICAL", Value: s.Patient.Name}}
		}
		s.Phase = Done
		return s, []wf.Effect{wf.Log{Msg: "labs normal", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
	case wf.Failed:
		s.Phase = Escalated
		return s, []wf.Effect{wf.Log{Msg: "labs unavailable"}}
	}
	return s, nil
}
