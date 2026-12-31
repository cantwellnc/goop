// Package phi is a Jeeves-lite policy container: a sensitive value carries a
// policy and a default, and only trusted sinks may "concretize" it.
package phi

import (
	"fmt"
	"log/slog"
)

type Sink string

const (
	SinkLog         Sink = "log"
	SinkClinicianUI Sink = "clinician-ui"
	SinkAnalytics   Sink = "analytics"
)

type Policy func(Sink) bool

// AllowOnly admits exactly the sinks given. It copies them, so a caller editing its
// slice afterwards cannot widen the policy.
func AllowOnly(sinks ...Sink) Policy {
	sinks = append([]Sink(nil), sinks...)
	return func(s Sink) bool {
		for _, x := range sinks {
			if x == s {
				return true
			}
		}
		return false
	}
}

// Sensitive's fields are unexported: code outside this package cannot read or forge them.
//
// The value is captured by a closure, not stored in a field. Code that prints a struct
// holding a Sensitive in an *unexported* field reaches it by reflection, where fmt
// cannot call Format or String. With a plain field fmt would print the value; with a
// pointer it would still dereference it for a bad verb (%s on a pointer prints
// "%!s(*T=&{...})"). A func value prints as an address under every verb, reflection
// cannot read what it captured, and reflect refuses to call it through an unexported
// field. encoding/json, encoding/xml and encoding/gob skip unexported fields, and an
// exported field goes through the methods at the bottom of this file. A func field
// also makes Sensitive not comparable: use Equal, not ==.
type Sensitive[T any] struct {
	get func() sealed[T] // nil for the zero value
}

type sealed[T any] struct {
	v     T      // underlying value
	def   T      // default value; used when sent to untrusted sink
	allow Policy // policy describes what sinks are trusted to unwrap + get `v`
	// unsealed marks a value decoded by UnmarshalJSON that DecodeJSON has not yet
	// given a policy. It admits nothing until then (allow is nil).
	unsealed bool
}

func wrap[T any](s sealed[T]) Sensitive[T] { return Sensitive[T]{get: func() sealed[T] { return s }} }

func (s Sensitive[T]) open() sealed[T] {
	if s.get == nil {
		return sealed[T]{}
	}
	return s.get()
}

func New[T any](v, def T, allow Policy) Sensitive[T] {
	return wrap(sealed[T]{v: v, def: def, allow: allow})
}

// Concretize is Jeeves' output rule: real value if the policy admits this sink, else the default.
// Zero value (nil policy) fails closed. RESTRICTED: phicheck bans calls outside trusted packages.
func Concretize[T any](s Sensitive[T], to Sink) T {
	o := s.open()
	if o.allow != nil && o.allow(to) {
		return o.v
	}
	return o.def
}

// Reveal bypasses the policy. RESTRICTED: phicheck bans calls outside trusted packages.
func Reveal[T any](s Sensitive[T]) T { return s.open().v }

// Runtime redaction is defense in depth only. With the value inside a closure it also
// covers unexported struct fields under fmt (see Sensitive).
func (Sensitive[T]) String() string               { return "[PHI]" }
func (Sensitive[T]) GoString() string             { return "[PHI]" }
func (Sensitive[T]) Format(f fmt.State, _ rune)   { f.Write([]byte("[PHI]")) }
func (Sensitive[T]) MarshalJSON() ([]byte, error) { return []byte(`"[PHI]"`), nil }
func (Sensitive[T]) MarshalText() ([]byte, error) { return []byte("[PHI]"), nil }
func (Sensitive[T]) LogValue() slog.Value         { return slog.StringValue("[PHI]") }
