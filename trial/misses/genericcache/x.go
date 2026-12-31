// A generic cache built through an inferred constructor.
package genericcache

import (
	"log"

	"github.com/cantwellnc/goop/trial/patient"
)

type cache[T any] struct{ byID map[string]T }

func newCache[T any](m map[string]T) *cache[T] { return &cache[T]{m} }

func (c *cache[T]) dump() { log.Println("cache:", c.byID) }

type entry struct{ p patient.Patient }

func Leak(p patient.Patient) { newCache(map[string]entry{p.ID: {p}}).dump() }
