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
type Sensitive[T any] struct {
	v     T      // underlying value
	def   T      // default value; used when sent to untrusted sink
	allow Policy // policy describes what sinks are trusted to unwrap + get `v`
}

func New[T any](v, def T, allow Policy) Sensitive[T] { return Sensitive[T]{v, def, allow} }

// Concretize is Jeeves' output rule: real value if the policy admits this sink, else the default.
// Zero value (nil policy) fails closed. RESTRICTED: phicheck bans calls outside trusted packages.
func Concretize[T any](s Sensitive[T], to Sink) T {
	if s.allow != nil && s.allow(to) {
		return s.v
	}
	return s.def
}

// Reveal bypasses the policy. RESTRICTED: phicheck bans calls outside trusted packages.
func Reveal[T any](s Sensitive[T]) T { return s.v }

// Runtime redaction is defense in depth only (it does NOT cover unexported struct fields under fmt).
func (Sensitive[T]) String() string               { return "[PHI]" }
func (Sensitive[T]) GoString() string             { return "[PHI]" }
func (Sensitive[T]) Format(f fmt.State, _ rune)   { f.Write([]byte("[PHI]")) }
func (Sensitive[T]) MarshalJSON() ([]byte, error) { return []byte(`"[PHI]"`), nil }
func (Sensitive[T]) LogValue() slog.Value         { return slog.StringValue("[PHI]") }
