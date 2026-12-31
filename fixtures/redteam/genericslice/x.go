// A generic body sees []T, map[K]T or *T, any of which may hold PHI. Runtime
// redaction does not cover unexported fields, so only the checker can stop these.
package genericslice

import (
	"fmt"
	"log"

	"github.com/cantwellnc/goop/trusted/phi"
)

type visit struct{ name phi.Sensitive[string] }

func debugAll[T any](items []T)    { log.Printf("%+v", items) } // want PHI001
func byKey[T any](m map[string]T)  { fmt.Println(m) }           // want PHI001
func ptr[T any](p *T)              { fmt.Println(p) }           // want PHI001
func boxed[T any](items []T) any   { return items }             // want PHI002
func assigned[T any](v T)          { var x any = v; _ = x }     // want PHI002
func sink(x any)                   { fmt.Println(x) }
func forwarded[T any](items []T)   { sink(items) }      // want PHI002
func appended[T any](a []any, v T) { _ = append(a, v) } // want PHI002

type envelope struct{ data any }

func wrapped[T any](items []T) envelope { return envelope{data: items} } // want PHI002

type cache[T any] struct{ byID map[string]T }

func newCache[T any](m map[string]T) *cache[T] { return &cache[T]{m} }
func (c *cache[T]) dump()                      { log.Println(c.byID) } // want PHI001

// Fine: the value stays typed, or its constraint cannot hold PHI.
func same[T any](v T) T { var y T = v; return y }
func first[T any](xs []T) (z T) {
	for _, x := range xs {
		return x
	}
	return z
}
func ordered[T ~int | ~string](xs []T)   { fmt.Println(xs) }
func count[T any](xs []T)                { fmt.Println(len(xs)) }
func apply[T any](x T, f func(T) string) { _ = f(x) }

func Leak(p phi.Sensitive[string]) {
	v := visit{p}
	debugAll([]visit{v})
	byKey(map[string]visit{"a": v})
	ptr(&v)
	_ = boxed([]visit{v})
	assigned(v) // want PHI002
	forwarded([]visit{v})
	appended(nil, v) // want PHI002
	_ = wrapped([]visit{v})
	newCache(map[string]visit{"a": v}).dump()
}
