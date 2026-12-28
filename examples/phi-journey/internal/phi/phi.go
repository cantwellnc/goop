// Package phi holds values that must not leak into logs, errors or serialized
// output by accident.
package phi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
)

const redacted = "[REDACTED]"

// String is a sensitive string. Every formatting and encoding path yields
// "[REDACTED]"; Reveal is the only way to read the value, so a search for
// "Reveal(" lists every place PHI leaves this type.
type String struct {
	// A pointer, so that fmt's reflection over an unexported String field
	// prints an address rather than the value.
	v *string
	_ [0]func() // forbids ==, which would compare pointers; use Equal
}

// New wraps a sensitive value.
func New(s string) String { return String{v: &s} }

// Reveal returns the underlying value.
func (s String) Reveal() string {
	if s.v == nil {
		return ""
	}
	return *s.v
}

// IsZero reports whether the value is empty.
func (s String) IsZero() bool { return s.Reveal() == "" }

// Equal reports whether two values match.
func (s String) Equal(o String) bool { return s.Reveal() == o.Reveal() }

func (String) String() string               { return redacted }
func (String) Format(f fmt.State, _ rune)   { _, _ = io.WriteString(f, redacted) }
func (String) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (String) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// UnmarshalJSON lets decoders read directly into a String, so the value is
// never held in a plain string field.
func (s *String) UnmarshalJSON(b []byte) error {
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		return fmt.Errorf("phi: value is not a JSON string")
	}
	s.v = &v
	return nil
}

// Pseudonymizer derives stable, keyed tokens so that log and audit entries can
// be correlated without carrying identifiers.
type Pseudonymizer struct{ key []byte }

// NewPseudonymizer returns a Pseudonymizer using key, which must be secret:
// identifiers are low entropy, and an unkeyed hash of one is easily reversed.
func NewPseudonymizer(key []byte) *Pseudonymizer {
	return &Pseudonymizer{key: append([]byte(nil), key...)}
}

// Token returns the pseudonym for a value.
func (p *Pseudonymizer) Token(value string) string {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(value))
	return hex.EncodeToString(m.Sum(nil)[:12])
}
