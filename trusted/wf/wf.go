// Package wf is the closed effect/event vocabulary. Agent code returns Effects and
// receives Events; it cannot do anything else. TRUSTED: human-reviewed only.
package wf

import (
	"time"

	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

// Domain input types. PHI fields stay phi.Sensitive.
type Patient struct {
	Name phi.Sensitive[string]
	Ward string
}

type Labs struct{ Potassium float64 }

// RetryPolicy is declared on an effect and enforced by the interpreter.
type RetryPolicy struct {
	MaxAttempts int
	Backoff     time.Duration
}

var StandardRetry = RetryPolicy{MaxAttempts: 3, Backoff: time.Second}

// Effect is sealed: only this package can implement it.
type Effect interface{ isEffect() }

type Log struct {
	Msg    string
	Fields []sinklib.Field
}
type Query struct {
	Name  string
	Retry RetryPolicy
}
type Show struct { // to the clinician UI sink
	Label string
	Value phi.Sensitive[string]
}

// After asks the interpreter to wait D (on its injectable clock), then deliver Timeout{Name}.
type After struct {
	Name string
	D    time.Duration
}

// Parallel runs Effects concurrently inside the interpreter (agent code stays
// single-threaded). Outcome events are logged in Effects order, not completion order.
type Parallel struct{ Effects []Effect }

func (After) isEffect()    {}
func (Parallel) isEffect() {}
func (Log) isEffect()      {}
func (Query) isEffect()    {}
func (Show) isEffect()     {}

// Event is sealed too. Result and Failed are produced only by the interpreter.
type Event interface{ isEvent() }

type Start struct{ Patient Patient }
type Result struct {
	Name string
	Labs Labs
}
type Failed struct{ Name string } // only after retries are exhausted

type Timeout struct{ Name string } // result of After

func (Timeout) isEvent() {}
func (Start) isEvent()   {}
func (Result) isEvent()  {}
func (Failed) isEvent()  {}

// Step is the agent's entire contract: pure, total, no I/O.
type Step[S any] func(S, Event) (S, []Effect)
