// Ordinary code that moves PHI-bearing values around in memory without letting them
// leave. None of it may be reported.
package ordinary

import (
	"cmp"
	"slices"
	"sort"
	"sync"

	"github.com/cantwellnc/goop/trusted/phi"
)

type Patient struct {
	ID   string
	Name phi.Sensitive[string]
}

// Store embeds a mutex: calling Lock passes the mutex, not the whole store.
type Store struct {
	sync.RWMutex
	byID map[string]Patient
}

func (s *Store) Put(p Patient) {
	s.Lock()
	defer s.Unlock()
	s.byID[p.ID] = p
}

func (s *Store) Count() int {
	s.RLock()
	defer s.RUnlock()
	return len(s.byID)
}

type Guarded struct {
	mu   sync.Mutex
	once sync.Once
	wg   sync.WaitGroup
	rows []Patient
}

func (g *Guarded) Sorted() []Patient {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := slices.Clone(g.rows)
	slices.SortFunc(out, func(a, b Patient) int { return cmp.Compare(a.ID, b.ID) })
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	out = slices.DeleteFunc(out, func(p Patient) bool { return p.ID == "" })
	return out
}
