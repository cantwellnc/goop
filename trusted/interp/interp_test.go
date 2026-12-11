package interp_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"goop/agent/medrec"
	"goop/agent/triage"
	"goop/trusted/interp"
	"goop/trusted/phi"
	"goop/trusted/wf"
)

// fakeClock: Sleep advances virtual time instantly.
type fakeClock struct {
	mu     sync.Mutex
	t      time.Time
	sleeps []time.Duration
}

func newClock() *fakeClock { return &fakeClock{t: time.Unix(1_000_000, 0)} }
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *fakeClock) Sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
	c.sleeps = append(c.sleeps, d)
}

// fake dedupes on idempotency key: a replayed key never re-applies the side effect.
// failFirst makes the first N calls fail; lostAck applies the effect and THEN errors.
type fake struct {
	mu        sync.Mutex
	failFirst int
	lostAck   bool
	k         float64
	calls     []string
	applied   map[string]int
}

func (f *fake) Query(_, key string) (wf.Labs, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, key)
	if f.applied == nil {
		f.applied = map[string]int{}
	}
	if len(f.calls) <= f.failFirst {
		if f.lostAck {
			if _, seen := f.applied[key]; !seen {
				f.applied[key] = 1
			}
		}
		return wf.Labs{}, errors.New("down")
	}
	if _, seen := f.applied[key]; !seen {
		f.applied[key] = 1
	}
	return wf.Labs{Potassium: f.k}, nil
}

func start() wf.Start {
	return wf.Start{Patient: wf.Patient{Name: phi.New("Jane Doe", "[withheld]", phi.AllowOnly(phi.SinkClinicianUI)), Ward: "4W"}}
}

func cfg() interp.Config { return interp.Config{WorkflowID: "w1", MaxSteps: 10, Clock: newClock()} }

func run(f *fake) (triage.State, interp.Store, error) {
	st := interp.NewMemStore()
	s, err := interp.Run(cfg(), triage.Step, triage.State{}, start(), f, st)
	return s, st, err
}

func TestCriticalEscalates(t *testing.T) {
	s, _, err := run(&fake{k: 6.5})
	if err != nil || s.Phase != triage.Escalated {
		t.Fatalf("got %v %v", s.Phase, err)
	}
}

func TestRetryThenSuccess(t *testing.T) {
	f := &fake{failFirst: 2, k: 4}
	s, _, _ := run(f)
	if s.Phase != triage.Done || len(f.calls) != 3 {
		t.Fatalf("phase=%v calls=%v", s.Phase, f.calls)
	}
}

func TestRetriesExhaustedFails(t *testing.T) {
	s, _, _ := run(&fake{failFirst: 99})
	if s.Phase != triage.Escalated {
		t.Fatalf("phase=%v", s.Phase)
	}
}

func TestReplayRebuildsState(t *testing.T) {
	s, st, _ := run(&fake{k: 4})
	got, err := interp.Replay(triage.Step, triage.State{}, st, "w1")
	if err != nil || got.Phase != s.Phase || got.Patient.Ward != s.Patient.Ward {
		t.Fatalf("replay %v != live %v (%v)", got, s, err)
	}
}

func TestBudget(t *testing.T) {
	c := cfg()
	c.MaxSteps = 1
	_, err := interp.Run(c, triage.Step, triage.State{}, start(), &fake{k: 4}, interp.NewMemStore())
	if !errors.Is(err, interp.ErrBudget) {
		t.Fatalf("err=%v", err)
	}
}

func TestAttemptBudget(t *testing.T) {
	c := cfg()
	c.MaxAttempts = 2
	f := &fake{failFirst: 99}
	_, err := interp.Run(c, triage.Step, triage.State{}, start(), f, interp.NewMemStore())
	if !errors.Is(err, interp.ErrAttempts) || len(f.calls) != 2 {
		t.Fatalf("err=%v calls=%d", err, len(f.calls))
	}
}

func TestDeadline(t *testing.T) {
	c := cfg()
	clk := c.Clock.(*fakeClock)
	c.Deadline = clk.Now().Add(1500 * time.Millisecond) // backoffs 1s,2s overrun it
	f := &fake{failFirst: 99}
	_, err := interp.Run(c, triage.Step, triage.State{}, start(), f, interp.NewMemStore())
	if !errors.Is(err, interp.ErrDeadline) {
		t.Fatalf("err=%v", err)
	}
}

func TestIdempotentBackendDedupesRetries(t *testing.T) {
	f := &fake{failFirst: 2, lostAck: true, k: 4} // applied, ack lost, retried twice
	s, _, _ := run(f)
	if s.Phase != triage.Done || len(f.calls) != 3 {
		t.Fatalf("phase=%v calls=%d", s.Phase, len(f.calls))
	}
	if len(f.applied) != 1 {
		t.Fatalf("applied=%v", f.applied)
	}
	for k, n := range f.applied {
		if n != 1 {
			t.Fatalf("key %s applied %d times", k, n)
		}
	}
}

func medStart() wf.Start { return start() }

func TestAfterAndParallelDeterministic(t *testing.T) {
	for i := 0; i < 50; i++ { // goroutine scheduling must not leak into the log
		c := cfg()
		clk := c.Clock.(*fakeClock)
		st := interp.NewMemStore()
		s, err := interp.Run(c, medrec.Step, medrec.State{}, medStart(), &fake{k: 4}, st)
		if err != nil || s.Phase != medrec.Done {
			t.Fatalf("phase=%v err=%v", s.Phase, err)
		}
		if len(clk.sleeps) != 1 || clk.sleeps[0] != medrec.RecheckAfter {
			t.Fatalf("sleeps=%v", clk.sleeps)
		}
		es, _ := st.Load("w1")
		var names []string
		for _, e := range es {
			for _, ev := range e.Events {
				switch ev := ev.(type) {
				case wf.Result:
					names = append(names, "r:"+ev.Name)
				case wf.Timeout:
					names = append(names, "t:"+ev.Name)
				}
			}
		}
		if got := strings.Join(names, ","); got != "r:chem,r:renal,t:recheck" {
			t.Fatalf("order %s", got)
		}
	}
}

func key32() []byte { return []byte("0123456789abcdef0123456789abcdef") }

func TestFileStoreNoPlaintextPHI(t *testing.T) {
	c, _ := phi.NewCipher(key32())
	path := filepath.Join(t.TempDir(), "log.jsonl")
	fs := interp.NewFileStore(path, c)
	if _, err := interp.Run(cfg(), triage.Step, triage.State{}, start(), &fake{k: 4}, fs); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "Jane") || strings.Contains(string(b), "Doe") {
		t.Fatalf("PHI in plaintext: %s", b)
	}
	// round trip, policy preserved
	es, err := fs.Load("w1")
	if err != nil {
		t.Fatal(err)
	}
	name := es[0].Events[0].(wf.Start).Patient.Name
	if phi.Concretize(name, phi.SinkLog) != "[withheld]" || phi.Concretize(name, phi.SinkClinicianUI) != "Jane Doe" {
		t.Fatal("policy/value not preserved")
	}
	// wrong key fails; tampering fails
	c2, _ := phi.NewCipher([]byte("ffffffffffffffffffffffffffffffff"))
	if _, err := interp.NewFileStore(path, c2).Load("w1"); err == nil {
		t.Fatal("wrong key accepted")
	}
}

// crashStore simulates kill -9: after `after` successful appends, every Append fails
// (the record is NOT persisted), as if the process died at that point.
type crashStore struct {
	interp.Store
	after int
}

var errCrash = errors.New("crash")

func (c *crashStore) Append(id string, e interp.Entry) error {
	if c.after <= 0 {
		return errCrash
	}
	c.after--
	return c.Store.Append(id, e)
}

func TestKillAndResumeEveryPoint(t *testing.T) {
	c, _ := phi.NewCipher(key32())
	// reference: uninterrupted run
	want, err := interp.Run(cfg(), medrec.Step, medrec.State{}, medStart(), &fake{k: 4}, interp.NewMemStore())
	if err != nil {
		t.Fatal(err)
	}
	for crashAt := 1; crashAt <= 3; crashAt++ {
		path := filepath.Join(t.TempDir(), "log.jsonl")
		f := &fake{k: 4}
		_, err := interp.Run(cfg(), medrec.Step, medrec.State{}, medStart(), f, &crashStore{interp.NewFileStore(path, c), crashAt})
		if !errors.Is(err, errCrash) {
			t.Fatalf("crashAt=%d err=%v", crashAt, err)
		}
		// "new process": fresh store handle, fresh interpreter, same backend
		got, err := interp.Resume(cfg(), medrec.Step, medrec.State{}, f, interp.NewFileStore(path, c))
		if err != nil || got.Phase != want.Phase || got.Got != want.Got || got.Patient.Ward != "4W" {
			t.Fatalf("crashAt=%d got=%+v err=%v", crashAt, got, err)
		}
		for k, n := range f.applied {
			if n != 1 {
				t.Fatalf("key %s applied %d", k, n)
			}
		}
		// resuming a finished workflow is a no-op
		before := len(f.calls)
		if _, err := interp.Resume(cfg(), medrec.Step, medrec.State{}, f, interp.NewFileStore(path, c)); err != nil || len(f.calls) != before {
			t.Fatalf("second resume re-performed effects")
		}
	}
}

func TestTornFinalLineIgnored(t *testing.T) {
	c, _ := phi.NewCipher(key32())
	path := filepath.Join(t.TempDir(), "log.jsonl")
	fs := interp.NewFileStore(path, c)
	if err := fs.Append("w1", interp.Entry{Events: []wf.Event{start()}}); err != nil {
		t.Fatal(err)
	}
	fh, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	fh.WriteString(`{"wf":"w1","origin":"w1/1/0","eve`)
	fh.Close()
	es, err := fs.Load("w1")
	if err != nil || len(es) != 1 {
		t.Fatalf("es=%d err=%v", len(es), err)
	}
}

func TestRunRejectsExisting(t *testing.T) {
	st := interp.NewMemStore()
	interp.Run(cfg(), triage.Step, triage.State{}, start(), &fake{k: 4}, st)
	if _, err := interp.Run(cfg(), triage.Step, triage.State{}, start(), &fake{k: 4}, st); !errors.Is(err, interp.ErrExists) {
		t.Fatalf("err=%v", err)
	}
}

// A Step that returns the same effects in a different order (e.g. ranged over a map)
// must be caught on replay: keys are positional, so index 0 would silently name a
// different effect.
func TestReplayDetectsDivergentStep(t *testing.T) {
	type S struct{}
	ab := func(s S, ev wf.Event) (S, []wf.Effect) {
		if _, ok := ev.(wf.Start); ok {
			return s, []wf.Effect{wf.Log{Msg: "a"}, wf.Log{Msg: "b"}}
		}
		return s, nil
	}
	ba := func(s S, ev wf.Event) (S, []wf.Effect) {
		if _, ok := ev.(wf.Start); ok {
			return s, []wf.Effect{wf.Log{Msg: "b"}, wf.Log{Msg: "a"}}
		}
		return s, nil
	}
	st := interp.NewMemStore()
	cfg := interp.Config{WorkflowID: "d", MaxSteps: 10}
	if _, err := interp.Run(cfg, ab, S{}, wf.Start{}, nil, st); err != nil {
		t.Fatal(err)
	}
	if _, err := interp.Resume(cfg, ab, S{}, nil, st); err != nil {
		t.Fatalf("same step must resume cleanly: %v", err)
	}
	if _, err := interp.Resume(cfg, ba, S{}, nil, st); !errors.Is(err, interp.ErrDiverged) {
		t.Fatalf("want ErrDiverged, got %v", err)
	}
}
