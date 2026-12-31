// Storing PHI in a container that keeps it as `any` hides it from every later check,
// so these stay reported although slices and sync.Mutex do not.
package syncstore

import (
	"context"
	"sync"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct{ Name phi.Sensitive[string] }

func a(m *sync.Map, p P)         { m.Store("k", p) }                    // want PHI001
func b(ctx context.Context, p P) { _ = context.WithValue(ctx, "k", p) } // want PHI001
func c(pool *sync.Pool, p P)     { pool.Put(p) }                        // want PHI001
