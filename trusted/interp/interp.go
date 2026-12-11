// Package interp runs agent Step functions: owns the loop, durable event log,
// retries, idempotency keys, clock, parallelism and budgets. TRUSTED.
package interp

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"goop/trusted/sinklib"
	"goop/trusted/wf"
)

// Backend performs external queries. key is the idempotency key: the same key
// may be presented several times (retries, crash-resume) and must apply once.
type Backend interface {
	Query(name, key string) (wf.Labs, error)
}

// Clock is injectable so tests control time.
type Clock interface {
	Now() time.Time
	Sleep(time.Duration)
}

type realClock struct{}

func (realClock) Now() time.Time        { return time.Now() }
func (realClock) Sleep(d time.Duration) { time.Sleep(d) }

type Config struct {
	WorkflowID  string
	MaxSteps    int       // max events in the log (<=0: unlimited)
	MaxAttempts int       // max total backend attempts per invocation (<=0: unlimited)
	Deadline    time.Time // wall-clock cutoff on Clock (zero: none)
	Clock       Clock
}

var (
	ErrBudget   = errors.New("interp: step budget exceeded")
	ErrAttempts = errors.New("interp: attempt budget exceeded")
	ErrDeadline = errors.New("interp: deadline exceeded")
	ErrExists   = errors.New("interp: workflow already started; use Resume")
)

// Run durably records start, then drives the workflow to completion.
func Run[S any](cfg Config, step wf.Step[S], init S, start wf.Event, be Backend, st Store) (S, error) {
	prev, err := st.Load(cfg.WorkflowID)
	if err != nil {
		return init, err
	}
	if len(prev) > 0 {
		return init, ErrExists
	}
	if err := st.Append(cfg.WorkflowID, Entry{Events: []wf.Event{start}}); err != nil {
		return init, err
	}
	return drive(cfg, step, init, be, st)
}

// Resume rebuilds State by replaying the log, then performs the effects that
// were emitted but never completed (same idempotency keys), and continues.
func Resume[S any](cfg Config, step wf.Step[S], init S, be Backend, st Store) (S, error) {
	return drive(cfg, step, init, be, st)
}

// Replay rebuilds state from the stored log without performing any effects.
func Replay[S any](step wf.Step[S], init S, st Store, id string) (S, error) {
	es, err := st.Load(id)
	s := init
	for _, e := range es {
		for _, ev := range e.Events {
			s, _ = step(s, ev)
		}
	}
	return s, err
}

type pending struct {
	key string
	e   wf.Effect
}

type runner struct {
	cfg      Config
	be       Backend
	attempts atomic.Int64
}

func drive[S any](cfg Config, step wf.Step[S], init S, be Backend, st Store) (S, error) {
	if cfg.Clock == nil {
		cfg.Clock = realClock{}
	}
	r := &runner{cfg: cfg, be: be}
	entries, err := st.Load(cfg.WorkflowID)
	if err != nil {
		return init, err
	}
	s, n := init, 0
	done := map[string]bool{}
	var q []pending
	feed := func(ev wf.Event) {
		n++
		var effs []wf.Effect
		s, effs = step(s, ev)
		for i, e := range effs {
			if key := fmt.Sprintf("%s/%d/%d", cfg.WorkflowID, n, i); !done[key] {
				q = append(q, pending{key, e})
			}
		}
	}
	for _, e := range entries {
		if e.Origin != "" {
			done[e.Origin] = true
		}
	}
	for _, e := range entries {
		for _, ev := range e.Events {
			feed(ev)
		}
	}
	for len(q) > 0 {
		p := q[0]
		q = q[1:]
		outs, err := r.perform(p.e, p.key)
		if err != nil {
			return s, err // nothing recorded: effect stays pending for Resume
		}
		if cfg.MaxSteps > 0 && n+len(outs) > cfg.MaxSteps {
			return s, ErrBudget
		}
		// One atomic record = outcome events + completion marker.
		if err := st.Append(cfg.WorkflowID, Entry{Origin: p.key, Events: outs}); err != nil {
			return s, err
		}
		done[p.key] = true
		for _, ev := range outs {
			feed(ev)
		}
	}
	return s, nil
}

func (r *runner) expired() error {
	if !r.cfg.Deadline.IsZero() && r.cfg.Clock.Now().After(r.cfg.Deadline) {
		return ErrDeadline
	}
	return nil
}

func (r *runner) perform(e wf.Effect, key string) ([]wf.Event, error) {
	if err := r.expired(); err != nil {
		return nil, err
	}
	switch e := e.(type) {
	case wf.Log:
		sinklib.Log(e.Msg, e.Fields...)
	case wf.Show:
		sinklib.Clinician(os.Stdout, e.Label, e.Value)
	case wf.After:
		r.cfg.Clock.Sleep(e.D)
		if err := r.expired(); err != nil {
			return nil, err
		}
		return []wf.Event{wf.Timeout{Name: e.Name}}, nil
	case wf.Parallel:
		results := make([][]wf.Event, len(e.Effects))
		errs := make([]error, len(e.Effects))
		var wg sync.WaitGroup
		for i, c := range e.Effects {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results[i], errs[i] = r.perform(c, fmt.Sprintf("%s/p%d", key, i))
			}()
		}
		wg.Wait()
		var out []wf.Event
		for i := range results { // deterministic: child order, not completion order
			if errs[i] != nil {
				return nil, errs[i]
			}
			out = append(out, results[i]...)
		}
		return out, nil
	case wf.Query:
		max := e.Retry.MaxAttempts
		if max < 1 {
			max = 1
		}
		for a := 1; a <= max; a++ {
			if err := r.expired(); err != nil {
				return nil, err
			}
			if m := r.cfg.MaxAttempts; m > 0 && r.attempts.Add(1) > int64(m) {
				return nil, ErrAttempts
			}
			if labs, err := r.be.Query(e.Name, key); err == nil {
				return []wf.Event{wf.Result{Name: e.Name, Labs: labs}}, nil
			}
			if a < max {
				r.cfg.Clock.Sleep(e.Retry.Backoff * time.Duration(1<<(a-1)))
			}
		}
		return []wf.Event{wf.Failed{Name: e.Name}}, nil
	}
	return nil, nil
}
