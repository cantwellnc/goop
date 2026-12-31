// Package audit writes an append-only record of PHI access, one JSON object per
// line, separate from application logs.
package audit

import (
	"encoding/json"
	"io"
	"sync"
	"time"
)

// Event describes one access. Patients holds pseudonyms, never identifiers.
type Event struct {
	Time     time.Time `json:"time"`
	Actor    string    `json:"actor"`
	Action   string    `json:"action"`
	Outcome  string    `json:"outcome"`
	Patients []string  `json:"patients,omitempty"`
	Count    int       `json:"count,omitempty"`
}

// Logger writes events. It is safe for concurrent use.
type Logger struct {
	mu sync.Mutex
	w  io.Writer
}

// New returns a Logger writing to w.
func New(w io.Writer) *Logger { return &Logger{w: w} }

// Record writes an event. Callers must not release PHI if it fails.
func (l *Logger) Record(e Event) error {
	e.Time = time.Now().UTC()
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.w.Write(append(b, '\n'))
	return err
}
