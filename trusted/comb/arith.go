package comb

import "math"

// Integer is the set of built-in integer types accepted by Div and Mod.
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 |
		~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uintptr
}

// Div returns a/b (truncated toward zero), or None if b == 0 or the result
// overflows (the only overflow case is MinInt / -1 for signed types). Use it
// instead of the raw / operator, which panics on a zero divisor.
// Cost: O(1).
func Div[T Integer](a, b T) Option[T] {
	var zero T
	if b == zero {
		return None[T]()
	}
	q := a / b
	// Signed overflow: negative / negative must be positive. For unsigned
	// types a < zero is never true, so this never triggers.
	if a < zero && b < zero && q < zero {
		return None[T]()
	}
	return Some(q)
}

// Mod returns a%b (sign follows the dividend, as in Go), or None if b == 0.
// Use it instead of the raw % operator, which panics on a zero divisor.
// Cost: O(1).
func Mod[T Integer](a, b T) Option[T] {
	var zero T
	if b == zero {
		return None[T]()
	}
	return Some(a % b)
}

// Add returns a+b, or None if the sum overflows int64. Cost: O(1).
func Add(a, b int64) Option[int64] {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return None[int64]()
	}
	return Some(a + b)
}

// Mul returns a*b, or None if the product overflows int64. Cost: O(1).
func Mul(a, b int64) Option[int64] {
	if a == 0 || b == 0 {
		return Some[int64](0)
	}
	if (a == -1 && b == math.MinInt64) || (b == -1 && a == math.MinInt64) {
		return None[int64]()
	}
	p := a * b
	if p/b != a {
		return None[int64]()
	}
	return Some(p)
}

// SaturatingAdd returns a+b clamped to [MinInt64, MaxInt64]. Cost: O(1).
func SaturatingAdd(a, b int64) int64 {
	if b > 0 && a > math.MaxInt64-b {
		return math.MaxInt64
	}
	if b < 0 && a < math.MinInt64-b {
		return math.MinInt64
	}
	return a + b
}

// SumChecked adds the first Cap elements of xs. It returns None if any
// partial sum overflows int64; otherwise Some(total). The sum of an empty or
// nil slice is Some(0). Prefer this when an overflow must be noticed.
// Cost: O(n), n = min(len(xs), Cap). Does not modify xs.
func SumChecked(xs []int64) Option[int64] {
	var total int64
	for _, x := range capped(xs) {
		r := Add(total, x)
		if r.IsNone() {
			return r
		}
		total = r.Get(0)
	}
	return Some(total)
}

// Sum adds the first Cap elements of xs, saturating at MaxInt64/MinInt64 on
// overflow instead of wrapping. Note that saturation happens per step, so for
// mixed-sign input near the limits the result can differ from the true sum;
// use SumChecked if exactness matters. The sum of an empty or nil slice is 0.
// Cost: O(n), n = min(len(xs), Cap). Does not modify xs.
func Sum(xs []int64) int64 {
	var total int64
	for _, x := range capped(xs) {
		total = SaturatingAdd(total, x)
	}
	return total
}
