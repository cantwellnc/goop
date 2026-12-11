// Package medrec is UNTRUSTED agent-written code: fetch two lab panels in
// parallel, then schedule a recheck after a delay. Pure step function.
package medrec

import (
	"time"

	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

type Phase int

const (
	Idle Phase = iota
	Fetching
	WaitingRecheck
	Done
	Escalated
)

type State struct {
	Phase   Phase
	Patient wf.Patient
	Got     int
	MaxK    float64
}

const (
	criticalPotassium = 6.0
	RecheckAfter      = 4 * time.Hour
)

func Step(s State, ev wf.Event) (State, []wf.Effect) {
	switch ev := ev.(type) {
	case wf.Start:
		s.Patient, s.Phase = ev.Patient, Fetching
		return s, []wf.Effect{wf.Parallel{Effects: []wf.Effect{
			wf.Query{Name: "chem", Retry: wf.StandardRetry},
			wf.Query{Name: "renal", Retry: wf.StandardRetry},
		}}}
	case wf.Result:
		s.Got++
		if ev.Labs.Potassium > s.MaxK {
			s.MaxK = ev.Labs.Potassium
		}
		if s.Got < 2 {
			return s, nil
		}
		if s.MaxK >= criticalPotassium {
			s.Phase = Escalated
			return s, []wf.Effect{wf.Show{Label: "CRITICAL", Value: s.Patient.Name}}
		}
		s.Phase = WaitingRecheck
		return s, []wf.Effect{wf.After{Name: "recheck", D: RecheckAfter}}
	case wf.Timeout:
		s.Phase = Done
		return s, []wf.Effect{wf.Log{Msg: "recheck due", Fields: []sinklib.Field{sinklib.Str("ward", s.Patient.Ward)}}}
	case wf.Failed:
		s.Phase = Escalated
		return s, []wf.Effect{wf.Log{Msg: "panel unavailable"}}
	}
	return s, nil
}
