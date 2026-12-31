package fhir

import "strconv"

// Reason says what went wrong. The set is closed and every message is a fixed
// string: no Reason, Path or Offset is ever derived from input content.
type Reason string

const (
	ReasonRead        Reason = "cannot read input"
	ReasonTooLarge    Reason = "input too large"
	ReasonSyntax      Reason = "malformed JSON"
	ReasonTrailing    Reason = "data after the resource"
	ReasonDepth       Reason = "nesting too deep"
	ReasonComplex     Reason = "too many elements"
	ReasonDuplicate   Reason = "duplicate field"
	ReasonUnknown     Reason = "unknown field"
	ReasonType        Reason = "wrong JSON type"
	ReasonValue       Reason = "invalid value"
	ReasonMissing     Reason = "missing required field"
	ReasonResource    Reason = "not a Patient resource"
	ReasonContentType Reason = "unsupported content type"
	ReasonOption      Reason = "invalid option"
	ReasonInternal    Reason = "internal error"
)

// Error is the only error type this package returns. Path names a schema
// location (for example "name[0].family"); it is built from constants in this
// package and array indexes, never from input keys or values. Offset is the
// byte position in the input, or -1 when there is none.
//
// Error has no Unwrap method on purpose: the underlying encoding/json,
// time and I/O errors quote input and are dropped at the point they arise.
type Error struct {
	Reason Reason
	Path   string
	Offset int64
}

func (e *Error) Error() string {
	s := "fhir: " + string(e.Reason)
	if e.Path != "" {
		s += " at " + e.Path
	}
	if e.Offset >= 0 {
		s += " (offset " + strconv.FormatInt(e.Offset, 10) + ")"
	}
	return s
}

func fail(r Reason, path string, off int64) *Error { return &Error{Reason: r, Path: path, Offset: off} }
