// Package comb is the closed combinator library: the vocabulary of total,
// panic-free, bounded functions that agent-written code uses instead of raw
// loops, recursion, indexing, division and nil.
//
// Rules shared by every function (read these once):
//
//   - Pure: functions never mutate their input slices. Slice results are
//     always freshly allocated and never alias an input. Results are never nil
//     (an empty result is a non-nil empty slice), so len() is the only
//     emptiness check you need. nil inputs are treated as empty.
//   - Bounded: every function looks at no more than the first Cap (10_000)
//     elements of any input slice and silently ignores the rest. No error is
//     returned; if you must detect this, test WithinCap(xs) first. Output size
//     is therefore at most Cap.
//   - Total: no function panics for any input, provided the callbacks you pass
//     do not panic. Callbacks must be pure and total themselves. A nil
//     callback is treated as the identity or "no match" where sensible
//     (documented per function) rather than panicking.
//   - Costed: each doc comment states time cost in n = min(len(input), Cap),
//     excluding the cost of your callbacks (which are called O(n) times
//     unless stated otherwise).
//
// Absence is expressed with Option, never nil or sentinel values.
package comb

import (
	"cmp"
	"sort"
)

// Cap is the maximum number of elements any combinator will read from an
// input slice or produce in an output slice. Excess input elements are
// ignored (truncated), never an error.
const Cap = 10_000

// WithinCap reports whether len(xs) <= Cap, i.e. whether the combinators will
// see all of xs. Cost: O(1).
func WithinCap[T any](xs []T) bool { return len(xs) <= Cap }

// capped returns the first Cap elements of xs (a view, not a copy). Internal
// use only: callers must not retain or mutate it.
func capped[T any](xs []T) []T {
	if len(xs) > Cap {
		return xs[:Cap]
	}
	return xs
}

// Map returns a new slice with f applied to each element, in order.
// If f is nil the result is empty. Cost: O(n).
func Map[T, U any](xs []T, f func(T) U) []U {
	in := capped(xs)
	out := make([]U, 0, len(in))
	if f == nil {
		return out
	}
	for _, x := range in {
		out = append(out, f(x))
	}
	return out
}

// Filter returns a new slice of the elements for which keep returns true, in
// original order. If keep is nil the result is empty. Cost: O(n).
func Filter[T any](xs []T, keep func(T) bool) []T {
	in := capped(xs)
	out := make([]T, 0, len(in))
	if keep == nil {
		return out
	}
	for _, x := range in {
		if keep(x) {
			out = append(out, x)
		}
	}
	return out
}

// Fold reduces xs left to right: acc = f(acc, x) starting from init, and
// returns the final acc. Empty input returns init. If f is nil, returns init.
// Cost: O(n). For integer sums prefer Sum or SumChecked (overflow-aware).
func Fold[T, A any](xs []T, init A, f func(A, T) A) A {
	acc := init
	if f == nil {
		return acc
	}
	for _, x := range capped(xs) {
		acc = f(acc, x)
	}
	return acc
}

// Group is one bucket produced by GroupBy.
type Group[K comparable, T any] struct {
	Key   K
	Items []T
}

// GroupBy partitions xs by key(x). Groups are returned in order of first
// appearance of each key and items keep their original relative order, so the
// result is deterministic (no map iteration order leaks out). If key is nil
// the result is empty. Cost: O(n) expected time (uses an internal hash map for
// lookup) and O(n) memory.
func GroupBy[T any, K comparable](xs []T, key func(T) K) []Group[K, T] {
	in := capped(xs)
	out := make([]Group[K, T], 0)
	if key == nil {
		return out
	}
	idx := make(map[K]int)
	for _, x := range in {
		k := key(x)
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, Group[K, T]{Key: k, Items: []T{}})
		}
		out[i].Items = append(out[i].Items, x)
	}
	return out
}

// Find returns Some(first element satisfying pred), or None if there is none
// (including empty/nil input or nil pred). Cost: O(n), stops early.
func Find[T any](xs []T, pred func(T) bool) Option[T] {
	if pred == nil {
		return None[T]()
	}
	for _, x := range capped(xs) {
		if pred(x) {
			return Some(x)
		}
	}
	return None[T]()
}

// Take returns a new slice with the first n elements of xs. If n <= 0 the
// result is empty; if n exceeds len(xs) or Cap, you get all (up to Cap)
// elements. Cost: O(min(n, len(xs), Cap)).
func Take[T any](xs []T, n int) []T {
	in := capped(xs)
	if n < 0 {
		n = 0
	}
	if n > len(in) {
		n = len(in)
	}
	out := make([]T, n)
	copy(out, in[:n])
	return out
}

// Sort returns a new slice with the elements of xs ordered ascending by
// key(x). The sort is stable: elements with equal keys keep their original
// relative order. key is evaluated exactly once per element. Floating-point
// NaN keys sort before all other values (cmp.Compare semantics), so the
// order is always well defined. If key is nil, returns an unsorted copy.
// Cost: O(n log n) comparisons, O(n) extra memory.
func Sort[T any, K cmp.Ordered](xs []T, key func(T) K) []T {
	in := capped(xs)
	out := make([]T, len(in))
	copy(out, in)
	if key == nil || len(in) < 2 {
		return out
	}
	type pair struct {
		k K
		v T
	}
	ps := make([]pair, len(in))
	for i, x := range in {
		ps[i] = pair{key(x), x}
	}
	sort.SliceStable(ps, func(i, j int) bool { return cmp.Less(ps[i].k, ps[j].k) })
	for i := range ps {
		out[i] = ps[i].v
	}
	return out
}

// Any reports whether pred holds for at least one element. False for
// empty/nil input or nil pred. Cost: O(n), stops early.
func Any[T any](xs []T, pred func(T) bool) bool {
	return Find(xs, pred).IsSome()
}

// All reports whether pred holds for every element. True for empty/nil input
// (vacuous truth); false if pred is nil and xs is non-empty.
// Cost: O(n), stops early.
func All[T any](xs []T, pred func(T) bool) bool {
	in := capped(xs)
	if len(in) == 0 {
		return true
	}
	if pred == nil {
		return false
	}
	for _, x := range in {
		if !pred(x) {
			return false
		}
	}
	return true
}

// Count returns how many elements satisfy pred (0 if pred is nil). The result
// is at most Cap. Cost: O(n).
func Count[T any](xs []T, pred func(T) bool) int {
	if pred == nil {
		return 0
	}
	n := 0
	for _, x := range capped(xs) {
		if pred(x) {
			n++
		}
	}
	return n
}

// At returns Some(xs[i]) if 0 <= i < len(xs) and i < Cap, else None. Use it
// instead of raw indexing, which panics when out of range. Cost: O(1).
func At[T any](xs []T, i int) Option[T] {
	if i < 0 || i >= len(xs) || i >= Cap {
		return None[T]()
	}
	return Some(xs[i])
}

// Entry is one key/value pair of a map, as returned by Entries.
type Entry[K cmp.Ordered, V any] struct {
	Key   K
	Value V
}

// Entries returns m's pairs sorted by key ascending. This is the only way agent
// code may iterate a map: Go randomizes map iteration order, and the interpreter's
// replay needs the same effects in the same order every time. nil m gives an
// empty, non-nil slice. At most Cap pairs (the smallest keys) are returned.
// Cost: O(n log n) in len(m), plus O(n) memory.
func Entries[K cmp.Ordered, V any](m map[K]V) []Entry[K, V] {
	out := make([]Entry[K, V], 0, len(m))
	for k, v := range m {
		out = append(out, Entry[K, V]{Key: k, Value: v})
	}
	sort.Slice(out, func(i, j int) bool { return cmp.Less(out[i].Key, out[j].Key) })
	if len(out) > Cap {
		out = out[:Cap]
	}
	return out
}
