package interp

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"goop/trusted/phi"
	"goop/trusted/wf"
)

// Entry is one atomic log record. Origin is the idempotency key of the effect
// whose completion this records ("" for the initial Start); Events are its
// outcomes (possibly none, e.g. Log/Show) in deterministic order.
type Entry struct {
	Origin string
	// FP fingerprints the effect Origin completed (kind and non-PHI identity, see
	// fingerprint). On replay, a key that now names a different effect means Step
	// is not deterministic or changed since the log was written: ErrDiverged.
	FP     string
	Events []wf.Event
}

// Store is an append-only per-workflow log.
type Store interface {
	Append(workflowID string, e Entry) error
	Load(workflowID string) ([]Entry, error)
}

// MemStore is the in-memory Store.
type MemStore struct {
	mu sync.Mutex
	m  map[string][]Entry
}

func NewMemStore() *MemStore { return &MemStore{m: map[string][]Entry{}} }

func (s *MemStore) Append(id string, e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[id] = append(s.m[id], e)
	return nil
}

func (s *MemStore) Load(id string) ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.m[id]...), nil
}

// FileStore is a JSON-lines Store. PHI is NEVER written in plaintext: every
// phi.Sensitive field is AES-GCM sealed (phi.Seal) under the caller's key, bound
// to workflow id + record position via AAD. Non-PHI fields (ward, lab values)
// are plaintext. Risk: key custody is the whole guarantee (see phi/seal.go and
// docs/06-store-notes.md); a torn final line from a crash is ignored on Load.
type FileStore struct {
	mu   sync.Mutex
	path string
	c    *phi.Cipher
}

func NewFileStore(path string, c *phi.Cipher) *FileStore { return &FileStore{path: path, c: c} }

type wireEvent struct {
	T      string  `json:"t"`
	Name   string  `json:"name,omitempty"`
	Sealed string  `json:"sealed,omitempty"` // sealed patient name
	Ward   string  `json:"ward,omitempty"`
	K      float64 `json:"k,omitempty"`
}

type wireLine struct {
	WF     string      `json:"wf"`
	Origin string      `json:"origin,omitempty"`
	FP     string      `json:"fp,omitempty"`
	Events []wireEvent `json:"events"`
}

func aad(id, field string) string { return id + "|" + field }

func (f *FileStore) encode(id string, e Entry) (wireLine, error) {
	l := wireLine{WF: id, Origin: e.Origin, FP: e.FP, Events: []wireEvent{}}
	for _, ev := range e.Events {
		switch ev := ev.(type) {
		case wf.Start:
			tok, err := phi.Seal(f.c, ev.Patient.Name, aad(id, "patient.name"))
			if err != nil {
				return l, err
			}
			l.Events = append(l.Events, wireEvent{T: "start", Sealed: tok, Ward: ev.Patient.Ward})
		case wf.Result:
			l.Events = append(l.Events, wireEvent{T: "result", Name: ev.Name, K: ev.Labs.Potassium})
		case wf.Failed:
			l.Events = append(l.Events, wireEvent{T: "failed", Name: ev.Name})
		case wf.Timeout:
			l.Events = append(l.Events, wireEvent{T: "timeout", Name: ev.Name})
		default:
			return l, fmt.Errorf("interp: cannot encode event %T", ev)
		}
	}
	return l, nil
}

func (f *FileStore) decode(id string, l wireLine) (Entry, error) {
	e := Entry{Origin: l.Origin, FP: l.FP}
	for _, w := range l.Events {
		switch w.T {
		case "start":
			name, err := phi.Open[string](f.c, w.Sealed, aad(id, "patient.name"))
			if err != nil {
				return e, err
			}
			e.Events = append(e.Events, wf.Start{Patient: wf.Patient{Name: name, Ward: w.Ward}})
		case "result":
			e.Events = append(e.Events, wf.Result{Name: w.Name, Labs: wf.Labs{Potassium: w.K}})
		case "failed":
			e.Events = append(e.Events, wf.Failed{Name: w.Name})
		case "timeout":
			e.Events = append(e.Events, wf.Timeout{Name: w.Name})
		default:
			return e, fmt.Errorf("interp: unknown event type %q", w.T)
		}
	}
	return e, nil
}

func (f *FileStore) Append(id string, e Entry) error {
	l, err := f.encode(id, e)
	if err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fh, err := os.OpenFile(f.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer fh.Close()
	if _, err := fh.Write(append(b, '\n')); err != nil {
		return err
	}
	return fh.Sync()
}

func (f *FileStore) Load(id string) ([]Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fh, err := os.Open(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	var lines [][]byte
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		lines = append(lines, append([]byte(nil), sc.Bytes()...))
	}
	var out []Entry
	for i, b := range lines {
		var l wireLine
		if err := json.Unmarshal(b, &l); err != nil {
			if i == len(lines)-1 {
				break // torn write from a crash
			}
			return nil, fmt.Errorf("interp: corrupt log line %d: %w", i+1, err)
		}
		if l.WF != id {
			continue
		}
		e, err := f.decode(id, l)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, sc.Err()
}
