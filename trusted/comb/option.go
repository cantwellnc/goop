package comb

// Option is a value that is either present (Some) or absent (None). It
// replaces nil pointers and "zero value means missing" conventions in agent
// code. The zero value of Option[T] is None.
//
// Option has no field you can read directly and no method that panics. To
// extract the value you must supply a default: opt.Get(def).
type Option[T any] struct {
	val T
	ok  bool
}

// Some returns an Option holding v. Cost: O(1).
func Some[T any](v T) Option[T] { return Option[T]{val: v, ok: true} }

// None returns an empty Option. Cost: O(1).
func None[T any]() Option[T] { return Option[T]{} }

// Get returns the held value, or def if the Option is None.
// This is the only way to read an Option, so absence is always handled.
// Cost: O(1).
func (o Option[T]) Get(def T) T {
	if o.ok {
		return o.val
	}
	return def
}

// IsSome reports whether the Option holds a value. Cost: O(1).
func (o Option[T]) IsSome() bool { return o.ok }

// IsNone reports whether the Option is empty. Cost: O(1).
func (o Option[T]) IsNone() bool { return !o.ok }

// MapOption applies f to the held value if present, else returns None.
// Cost: O(1) plus the cost of f.
func MapOption[T, U any](o Option[T], f func(T) U) Option[U] {
	if !o.ok {
		return None[U]()
	}
	return Some(f(o.val))
}
