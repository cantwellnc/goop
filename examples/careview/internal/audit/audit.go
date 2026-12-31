// Package audit records who read or wrote which patient's chart. Patients appear only
// as pseudonyms (phi.Pseudonym of the MRN), so the trail can be shipped to the log
// pipeline and still be joined by anyone holding the key.
package audit

import (
	"encoding/json"
	"io"
	"sync"
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Event is one audit line.
type Event struct {
	Time    time.Time `json:"time"`
	Actor   string    `json:"actor"`
	Action  string    `json:"action"`
	Subject string    `json:"subject"` // pseudonym of the patient's MRN
	Count   int       `json:"count,omitempty"`
}

// Trail writes events as JSON lines.
type Trail struct {
	mu  sync.Mutex
	enc *json.Encoder
	now func() time.Time
}

func NewTrail(w io.Writer) *Trail {
	return &Trail{enc: json.NewEncoder(w), now: time.Now}
}

// Record writes one event about one patient.
func (t *Trail) Record(actor, action string, mrn phi.Sensitive[string]) error {
	subject, err := phi.Pseudonym(mrn)
	if err != nil {
		return err
	}
	return t.write(Event{Actor: actor, Action: action, Subject: subject})
}

// RecordList writes one event for a list read, without subjects.
func (t *Trail) RecordList(actor, action string, count int) error {
	return t.write(Event{Actor: actor, Action: action, Count: count})
}

func (t *Trail) write(e Event) error {
	e.Time = t.now().UTC()
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.enc.Encode(e)
}
