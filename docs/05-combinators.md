# Closed combinator library (`trusted/comb`)

Trusted package implementing the "closed combinator library" from doc 02. Agent code uses these instead of raw loops, recursion, indexing, `/`, `%` and nil. Imports only `cmp`, `math` and `sort`.

## Guarantees

- **Pure.** Inputs are never mutated; slice outputs are fresh, never alias inputs, and are never nil. nil input equals empty input.
- **Total.** No function panics (given non-panicking callbacks). nil callbacks are handled and documented per function.
- **Bounded.** `Cap = 10_000`. Every function reads only the first `Cap` elements of an input and produces at most `Cap` elements. Excess is silently truncated, not an error; `WithinCap(xs)` detects it. `At` returns `None` for index >= `Cap`.
- **Costed.** Each doc comment states cost in n = min(len, Cap).

## API

| Function | Cost | Notes |
| --- | --- | --- |
| `Option[T]`, `Some`, `None`, `.Get(def)`, `.IsSome`, `.IsNone`, `MapOption` | O(1) | Zero value is None; no accessor that panics |
| `Map`, `Filter`, `Fold` | O(n) | |
| `GroupBy(xs, key)` | O(n) expected | Groups in first-appearance order (deterministic) |
| `Find` | O(n) | Returns `Option` |
| `Take(xs, n)` | O(min(n, len)) | n <= 0 gives empty |
| `Sort(xs, key)` | O(n log n) | Stable, key computed once per element, NaN sorts first |
| `Any`, `All`, `Count` | O(n) | `All` of empty is true |
| `At(xs, i)` | O(1) | `Option` |
| `Div`, `Mod` (any integer type) | O(1) | `None` on zero divisor; `Div` also `None` on MinInt/-1 |
| `Add`, `Mul` (int64) | O(1) | `None` on overflow |
| `SumChecked` | O(n) | `None` on overflow |
| `Sum`, `SaturatingAdd` | O(n) / O(1) | Saturate at MaxInt64/MinInt64 |

## Design choices to review

- Truncation at `Cap` rather than an error type keeps every function total with a simple signature, at the cost of silent data loss; callers that care use `WithinCap`.
- Overflow has both flavors: `SumChecked` (Option) and `Sum` (saturating). Saturation is per step, so mixed-sign input near the limits may differ from the true clamped sum.
- Arithmetic helpers are int64-only (platform-independent); `Div`/`Mod` are generic over integers.
- Library internals use loops and recursion-free code; the "no raw loops" ban applies to agent packages, not to this trusted package.
- Callbacks are assumed total and pure; the analyzer, not this package, must enforce that.
