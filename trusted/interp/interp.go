// Package interp runs agent Step functions: owns the loop, event log, retries,
// idempotency keys and budgets. TRUSTED.
package interp

import (
	"errors"
	"fmt"
	"os"
	"time"

	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

// Backend performs external queries. key is the idempotency key.
type Backend interface {
	Query(name, key string) (wf.Labs, error)
}

// Log is the append-only event log (in-memory for phase 1).
type Log struct{ Events []wf.Event }

type Config struct {
	WorkflowID string
	MaxSteps   int
	Sleep      func(time.Duration) // injectable for tests
}

var ErrBudget = errors.New("interp: step budget exceeded")

// Run feeds start to step, performs effects, feeds outcomes back, until no events remain.
func Run[S any](cfg Config, step wf.Step[S], init S, start wf.Event, be Backend, lg *Log) (S, error) {
	if cfg.Sleep == nil {
		cfg.Sleep = time.Sleep
	}
	s, queue, n := init, []wf.Event{start}, 0
	for len(queue) > 0 {
		ev := queue[0]
		queue = queue[1:]
		if n++; n > cfg.MaxSteps {
			return s, ErrBudget
		}
		lg.Events = append(lg.Events, ev)
		var effs []wf.Effect
		s, effs = step(s, ev)
		for i, e := range effs {
			key := fmt.Sprintf("%s/%d/%d", cfg.WorkflowID, n, i)
			queue = append(queue, perform(cfg, e, key, be)...)
		}
	}
	return s, nil
}

// Replay rebuilds state from the log without performing any effects.
func Replay[S any](step wf.Step[S], init S, lg *Log) S {
	s := init
	for _, ev := range lg.Events {
		s, _ = step(s, ev)
	}
	return s
}

func perform(cfg Config, e wf.Effect, key string, be Backend) []wf.Event {
	switch e := e.(type) {
	case wf.Log:
		sinklib.Log(e.Msg, e.Fields...)
	case wf.Show:
		sinklib.Clinician(os.Stdout, e.Label, e.Value)
	case wf.Query:
		max := e.Retry.MaxAttempts
		if max < 1 {
			max = 1
		}
		for a := 1; a <= max; a++ {
			if labs, err := be.Query(e.Name, key); err == nil {
				return []wf.Event{wf.Result{Name: e.Name, Labs: labs}}
			}
			if a < max {
				cfg.Sleep(e.Retry.Backoff * time.Duration(1<<(a-1)))
			}
		}
		return []wf.Event{wf.Failed{Name: e.Name}}
	}
	return nil
}
