# Library API: storage, equality, pseudonyms, JSON in and out

## Problem

Porting `examples/phi-journey` (branch `phi-journey-trial`, `docs/15-phi-journey-trial.md`)
found four places where the library forced workarounds that nothing checked:

1. `Sensitive` stored its value in a plain field. `fmt` cannot call `Format` on an unexported
   field, so `%+v` of a struct with an unexported `Sensitive` printed the cleartext (mutant 09).
2. There was no equality and no keyed pseudonym. The port compared patients through a plain
   `Key` (an HMAC computed in ingest next to each `phi.New`), and nothing checked that `Key`
   was a pseudonym and not the raw value (mutant 45).
3. Ingest could not decode JSON into `Sensitive` fields: `json.Unmarshal` into a PHI-bearing
   struct is PHI001 even in ingest. The port needed 102 lines of plain wire structs.
4. `WriteJSON` wrote only an object at the top level, and `JSONArr` took only arrays of
   objects, so the port had to change its API's response shape.

## Decision

Everything new is in the two trusted packages that already exist. A new package would have
needed another `-trusted` entry and another copy in every adopting module.

- **Storage.** `Sensitive[T]` now holds one unexported `func` field whose closure captured the
  value, default and policy. A pointer is not enough: for a verb a pointer does not support
  (`%s`, `%q`, `%t`, `%e`, ...) `fmt` prints the pointee (`%!s(*T=&{...})`). A func prints as an
  address under every verb, reflection cannot read what it captured, and `reflect` refuses to
  call a func reached through an unexported field. The func field also makes `==` on `Sensitive`
  a compile error, as the `Policy` field did before.
- **Equality** is unrestricted. It is what record linkage needs, and it leaks one bit. It is not
  a guessing oracle for untrusted code, which cannot make a `Sensitive` holding a chosen value
  (`phi.New` is PHI005). The exception is the zero value, so code can learn whether a value is
  empty.
- **Pseudonyms** are HMAC-SHA256 under a process-wide key, registered once at start-up like
  `SetLogDestination`. `Pseudonym` is unrestricted: its output is a plain string, safe to log,
  audit and use as a map key.
- **JSON decoding** is `phi.DecodeJSON`. Each `Sensitive` field's sinks are named in a `phi`
  struct tag. `DecodeJSON` mints policies, so it is ingest-only, like `phi.New`.
- **JSON encoding** gets an unkeyed `JSONValue`. `WriteJSON` is now `WriteJSONValue` of an
  object. A top-level array was refused because of legacy JSON hijacking, and browsers
  have not been open to that attack for about 15 years. These responses also carry `nosniff` and
  `Cross-Origin-Resource-Policy: same-origin`.

Checker change: `checker/library.go` (one `init`, two table entries). Fixtures are
`fixtures/redteam/libapi` (application code: PHI005 and PHI003) and `ingest/fake/json.go` (ingest:
clean, pinned by `cmd/phicheck/library_test.go`).

## API

`trusted/phi`:

```go
func Equal[T comparable](a, b Sensitive[T]) bool

const MinPseudonymKeyLen = 32
func SetPseudonymKey(key []byte) error       // start-up only (PHI003); first call wins; key copied
func Pseudonym(s Sensitive[string]) (string, error) // hex(HMAC-SHA256(key, v)[:16]); ErrNoPseudonymKey before a key

func DecodeJSON(data []byte, v any) error   // ingest and trusted only (PHI005)
type TagError struct{ Field, Problem string }
var ErrJSONTarget, ErrJSONSyntax, ErrJSONType, ErrNoPseudonymKey, ErrPseudonymKeyAlreadySet, ErrShortPseudonymKey error
func (*Sensitive[T]) UnmarshalJSON([]byte) error // admits no sink until DecodeJSON seals it
func (Sensitive[T]) MarshalText() ([]byte, error) // "[PHI]", for encoding/xml and gob
```

```go
type Visit struct {
    ID    string                  `json:"id"`
    Name  phi.Sensitive[string]   `json:"name" phi:"served"`
    Notes []phi.Sensitive[string] `json:"notes" phi:"-"` // admits no sink
}
var v Visit
err := phi.DecodeJSON(body, &v) // in ingest/
```

- The tag on the nearest struct field applies through pointers, slices, arrays and map values. It
  does not reach into a nested struct, whose `Sensitive` fields need their own tags.
- A tag names a reviewed grant from `trusted/phi/grants.go` (`clinician-only`, `stored`,
  `served`), which `ingest/grant` also uses, or `-` for none. It cannot name a sink, so no tag
  admits the log. phicheck reports any other value (PHI005) at build time.
- Tags are checked against the type before decoding. A missing tag, an unknown grant, a
  `Sensitive` map key or a `Sensitive` in an unexported embedded struct is a `*TagError`, even
  when the input lacks the field.
- Each value gets its grant's policy, and T's zero value as its default. A field that is absent
  or `null` stays a zero `Sensitive`, which admits nothing.
- Errors never quote the input. `json`'s own errors can contain a number or a character from the
  data, so they are replaced by `ErrJSONSyntax` and `ErrJSONType`.
- A `Sensitive` that was already in `v` keeps its policy, so `DecodeJSON` cannot relabel a value
  it did not decode. Plain `json.Unmarshal` (PHI001 outside trusted code) yields values that admit
  nothing.

`trusted/sinklib`:

```go
type JSONValue struct{ /* unexported */ }
func ValStr(string) JSONValue; func ValInt(int64) JSONValue; func ValBool(bool) JSONValue
func ValPHI(phi.Sensitive[string]) JSONValue; func ValPHIInt(phi.Sensitive[int64]) JSONValue
func ValObj(...JSONField) JSONValue; func ValArr(...JSONValue) JSONValue; func ValStrs(...string) JSONValue
func JSONVal(key string, v JSONValue) JSONField
func WriteJSONValue(w http.ResponseWriter, status int, v JSONValue) (Withheld, error)
```

`GET /journeys` can go back to `[{...}]`, and `"appointments":["a1"]` is
`sinklib.JSONVal("appointments", sinklib.ValStrs(ids...))`. A withheld `Sensitive` that is the
whole body is reported as `$`. Withheld paths in a top-level array look like `[1].patient`.

## What it costs and leaks

- **Storage.** Each `New` allocates a closure (one heap object, as the pointer would). A
  `Sensitive` still holds `T` by value inside the closure, so `Reveal` of a slice shares its
  backing array, as before. Redaction is still defense in depth. The checker remains the
  guarantee.
- **Equal** leaks equality: one bit per call, and with a loop over known records, which record
  matches. That is the same linkage a pseudonym gives. Do not use it on low-cardinality values
  (a lab result) where "same as record 7" says what the value is.
- **Pseudonym** leaks linkage across everything one key covers. Anyone with the key can test
  guesses, so an MRN's token is only as safe as the key. It ignores the value's policy, so a
  value that admits no sink can still be pseudonymized. Use it for identifiers, not measurements.
  It is one key per process, with no domain separation and no rotation. Two services with the
  same key produce joinable tokens. Start-up code that loads the key holds it as plain bytes.
  The key is not PHI-typed, and the checker does not follow it, except that a key that is a
  constant in the source, or a constant fallback assigned in the same function, is PHI003.
- **DecodeJSON** puts reflection and `encoding/json` inside `trusted/phi`, about 200 lines more of
  trusted code to review. A struct with tags chooses among the reviewed grants. Whoever writes or edits it
  decides which grant applies, and the checker cannot judge that choice. Keep
  such structs in `ingest/` under CODEOWNERS. Defaults are always zero. Unknown keys are ignored
  (as by `json.Unmarshal`). Types derived from `Sensitive` (`type N phi.Sensitive[T]`) are not
  decoded.
- **JSONValue** changes no policy: every `Sensitive` is still concretized against
  `SinkAPIResponse` and listed in `Withheld`. Arrays now count toward the nesting limit (16), so
  an array of objects nested 16 deep, which passed before, now fails with `ErrTooDeep`.
