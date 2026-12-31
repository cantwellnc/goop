package journey

import (
	"slices"
	"sync"
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
)

// Transition is a stage change observed between two polls.
type Transition struct {
	From Stage     `json:"from,omitempty"`
	To   Stage     `json:"to"`
	At   time.Time `json:"observed_at"`
}

// Record is a journey plus the stage changes seen since the service started.
type Record struct {
	Journey
	History []Transition
}

// Tracker holds the latest journeys in memory. It is safe for concurrent use.
type Tracker struct {
	mu      sync.RWMutex
	records map[string]Record
	updated time.Time
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker { return &Tracker{records: map[string]Record{}} }

// Update replaces the tracked journeys and returns the ones whose stage
// changed. Journeys no longer on the server are dropped.
func (t *Tracker) Update(journeys []Journey, at time.Time) []Record {
	t.mu.Lock()
	defer t.mu.Unlock()
	next := make(map[string]Record, len(journeys))
	var changed []Record
	for _, j := range journeys {
		old, ok := t.records[j.ID]
		// An ID reused for a different patient must not inherit history.
		if ok && !phi.Equal(old.Patient, j.Patient) {
			old, ok = Record{}, false
		}
		r := Record{Journey: j, History: old.History}
		if !ok || old.Stage != j.Stage {
			r.History = append(slices.Clone(old.History), Transition{From: old.Stage, To: j.Stage, At: at})
			changed = append(changed, r)
		}
		next[j.ID] = r
	}
	t.records, t.updated = next, at
	return changed
}

// List returns journeys sorted by ID, filtered by stage unless it is empty.
func (t *Tracker) List(stage Stage) []Record {
	t.mu.RLock()
	defer t.mu.RUnlock()
	out := []Record{}
	for _, r := range t.records {
		if stage == "" || r.Stage == stage {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Record) int {
		switch {
		case a.ID < b.ID:
			return -1
		case a.ID > b.ID:
			return 1
		}
		return 0
	})
	return out
}

// Get returns one journey.
func (t *Tracker) Get(id string) (Record, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	r, ok := t.records[id]
	return r, ok
}

// Updated is the time of the last successful poll, zero if there has been none.
func (t *Tracker) Updated() time.Time {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.updated
}
