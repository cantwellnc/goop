# FHIR ingestion adapter (`ingest/fhir`)

The Track A trial found that data stays invisible to `phicheck` until it is wrapped in
`phi.Sensitive` (`docs/09-track-a-trial.md`, "Unwrapped data"): the raw body held by a
handler, a record of plain strings, and error text that quotes a malformed value. This
adapter wraps PHI at the one place it enters and keeps input text out of every error.
All fixtures are synthetic.

## API

    fhir.Read(r io.Reader, opts fhir.Options) (fhir.Patient, error)
    fhir.FromRequest(w http.ResponseWriter, r *http.Request, opts fhir.Options) (fhir.Patient, error)
    func (Patient) MRN() (phi.Sensitive[string], bool)

- `Options.MaxBytes`: default 256 KiB, hard cap 8 MiB. Enforced by the adapter's own reader
  (at most `MaxBytes+1` bytes are pulled from the source) and, in `FromRequest`, also by
  `http.MaxBytesReader` when `w` is non-nil.
- `FromRequest` accepts only `application/fhir+json` and `application/json`. The handler
  never holds the bytes: there is no `[]byte` in the API.
- `Patient` has plain `ID` and `Ward`, and enumerated `Use`/`System`/`Kind` strings.
  Everything else that came from the input is `phi.Sensitive[string]`: names (family,
  given, text), identifier values, `BirthDate`, telecom values and address parts.
- The decoder is a token parser written for this package, not `json.Unmarshal` (`Sensitive`
  has no `UnmarshalJSON`, and `encoding/json` errors quote input). It rejects:
  duplicate keys (after unescaping, so `"name"` is caught), unknown keys at any depth,
  keys that differ only by case, wrong JSON types, trailing data, nesting over 12,
  more than 4096 values, arrays over 32 items, empty, over-long (256 bytes), non-UTF-8 or
  control-character strings, a `resourceType` other than `Patient`, and a missing `id`.
- Unknown keys are rejected rather than skipped. Real FHIR carries more (`gender`,
  `extension`, `text` narrative with PHI). Extending the schema is a reviewed change to
  this package; silently dropping data a sender believes it delivered is worse, and
  skipping unknown subtrees would make "what was read" depend on unreviewed input.
  `ward` is a local convention, not a FHIR element.

## Policy: reviewed grants

All PHI is sealed through one function, `seal(kind, value)`, the only `phi.New` call in the
package, under the read's grant. Default for every field: `"[withheld]"`.

The grant is `Options.Grant`, one of the reviewed, named policies in `ingest/grant`. The service
names one; it never writes a `phi.Policy` (audit P2: with clinician-ui only there was no
sanctioned way to persist or serve a record, which pushed services to write their own policy on
read-back, finding W1). All fields of one read share the grant, so moving a value between fields
cannot widen it. An unknown grant fails the read (`ReasonOption`).

| `Options.Grant` | Sinks that see the real value | When |
| --- | --- | --- |
| zero, `grant.ClinicianOnly` | clinician-ui | Display only. The default. |
| `grant.Stored` | clinician-ui, database | The service keeps the record (`sinklib.ArgPHI`) and reads it back with `sqlrow.PHIString(.., grant.Stored)`. |
| `grant.Served` | clinician-ui, database, api-response | An endpoint whose callers are entitled to the record (`sinklib.WriteJSON`/`WriteHTML`). |

No grant admits `log` or `analytics` (`ingest/grant` `TestTable`). `TestGrantPerOption` checks
every populated field against the database, API, clinician and log sinks through `sinklib`.

Why the default is clinician-ui only, per field:

| Field | Sinks that see the real value | Reason |
| --- | --- | --- |
| name (family, given, text) | clinician-ui | Direct identifier. Not log: logs are copied to tools and people outside the care team. `Patient.ID` is the correlation key for logs. |
| identifier value (MRN and others) | clinician-ui | Direct identifier and a join key across systems. Same reason; not log even though it is "just a number". |
| birthDate | clinician-ui | Direct identifier in combination, and a full date is one of the HIPAA Safe Harbor elements. Analytics would need a derived value (year or age band), which is a new field, not a wider policy. |
| telecom value | clinician-ui | Direct identifier. No outbound-notification sink exists in `phi`; when one is added, a line in `ingest/grant` and a review are the cost of granting it. |
| address parts | clinician-ui | Street, city and postal code are identifiers or quasi-identifiers. State and country could allow analytics, but nothing consumes that sink and unused grants are risk. |

No field allows `analytics` or `log`. A grant a service does not need is only exposure.
`TestPolicyAllFieldsClinicianOnly` checks every populated field against both sinks through
`sinklib` with the default; a zero `Sensitive` (absent field) fails closed.

Plain fields and why they are not wrapped:

| Field | Check | Why |
| --- | --- | --- |
| `ID` | letters, digits, `-`, `.`; 1 to 64 | Needed for logs and lookups; the shape rules out multi-word free text such as `Jane Doe`, not a single word or an MRN (see below). |
| `Ward` | letters, digits, `.`, `-`; 1 to 16 | Same. No space (audit F1: `Jane Doe` used to fit). |
| `Use`, `System`, identifier `Kind` | fixed list | Cannot hold input text. |
| identifier `system`, coding `system`/`display` | validated as strings, then dropped | Sender-chosen text that nothing needs. |

### Birth date: string, not `time.Time`

`BirthDate` is `Sensitive[string]`, validated at the boundary against `YYYY`, `YYYY-MM` or
`YYYY-MM-DD` with year 1800 or later (via `time.Parse`, whose error text is discarded).
`sinklib` takes only `Sensitive[string]`, and reading a `Sensitive[time.Time]` needs
`Reveal` or `Concretize`, which are banned outside trusted code. A time value would
therefore be unusable by the app, or tempt it to add a trusted helper. Needs such as age
belong here as an additional, separately wrapped derived field, with its own policy.
Partial dates are valid FHIR and are accepted. The upper bound is not checked (no clock in
this package), so a date in the future passes.

## Error design

- Every error is `*fhir.Error{Reason, Path, Offset}` and nothing else. `Reason` is one of a
  closed set of constants. `Path` is built from constants and array indexes (`name[0].family`).
  `Offset` is a byte position or absent.
- Errors from `encoding/json`, `time`, `mime`, `http.MaxBytesReader` and the caller's reader
  are never wrapped, formatted or returned: the decoder's text quotes the offending
  character or key, `time.Parse` quotes the whole value, and a reader may carry an address.
  There is no `Unwrap`.
- For an unknown field the path names the parent, not the key. A panic is recovered into
  `ReasonInternal`; the tests fail if it ever happens.
- Evidence: `TestErrorsNeverEchoInput` feeds 53 malformed and hostile inputs (secrets as keys,
  duplicate keys, enum values, ids, dates, truncated strings, bad escapes, invalid UTF-8,
  deep nesting, oversize bodies, failing readers whose message contains a secret) and checks
  that no 4-byte piece of any secret appears in the message. A control test shows the check
  does fire on `encoding/json`- and `time`-style messages. `TestRandomMutations` (20000
  fixed-seed mutations) and `FuzzRead` (`go test -fuzz FuzzRead -fuzztime 5s`, about 300k
  executions in the run for this change) additionally require every error to match a fixed
  grammar, which does not depend on guessing secrets.
- The 4-byte test only proves what the secrets cover. The structural argument is the stronger
  one: reviewers check that no input string reaches `fail`.

## What stops a developer from reading the body themselves

`phicheck` reports it as PHI008 (`docs/14-closing-holes.md`): `fixtures/fhirhandler/rawbody` used
to exit 0 because the data is `[]byte`, and now exits 1. The rule covers `r.Body` and related
request-body access outside `ingest/` and `trusted/`; it does not cover `r.FormValue`, the URL, or
non-`net/http` input. Besides the checker, what pushes against it:

1. The API makes it unnecessary: `FromRequest(w, r, opts)` is one call, has the size limit,
   and returns the typed result. The easy path and the safe path are the same path.
2. A convention test in the example (`TestNoRawBodyAccessInHandlers`) fails if a handler
   package mentions `.Body` or `.ReadAll`. It is a syntactic check on one directory, defeated
   by aliasing, helpers in other packages or reflection. Each app would have to copy it.
3. Code review of handlers. CODEOWNERS covers `ingest/` and `trusted/` but not application
   handlers; the owner of a service decides whether to require review there.

Outside those limits PHI008 is enforced; inside `ingest/` a reviewer must catch it.

## Review checklist for changes under `ingest/fhir`

This is a trusted area; the checker reports nothing here that a human reviewer must catch.

1. `phi.New` still appears exactly once (in `seal`), and it uses the read's grant from
   `ingest/grant`, never a policy written here.
2. A new grant, or a field that needs a different grant from the rest: a line in
   `ingest/grant` (never widen an existing one), justified here and in the PR. Never grant
   `log` to an identifier. A new `kind` must have a test row.
3. No path from an input string to an error: `fail` takes constants and indexes only; nothing
   uses `fmt.Errorf`, `%w`, `err.Error()` of a dependency, or `fmt.Sprintf` with a decoded
   value; no `Unwrap`. Check new imports (`strconv`, `url`, `net` parsers all quote input).
4. New plain-typed (unwrapped) output fields are enum or restricted-charset only. Free text
   is always sealed.
5. New schema keys are listed in `onlyKeys` and have a test with a hostile value in them, and
   the new path is added to the grammar in `msgGrammar`.
6. Limits (`maxDepth`, `maxNodes`, `maxItems`, `maxString`, `DefaultMaxBytes`) were not raised
   without reason. The reader limit still applies before any token is parsed.
7. Tests still run: `TestErrorsNeverEchoInput`, `TestRandomMutations`, `FuzzRead` seeds, and
   `phicheck ./ingest/fhir` exits 0.
8. No new exported function that returns a raw string derived from a sealed value, and no
   exported mutable policy (the grant table in `ingest/grant` is package-private).

## What remains unprotected

- Input read before the adapter. If a handler reads the body itself, `phicheck` is silent
  (see above).
- Shape is checked, meaning is not. `id` or `ward` can contain a name or MRN that happens to
  fit the character set (`TestKnownLimitShapeNotMeaning`: `"id":"MRN-7731905"` is accepted).
  A sender that puts PHI in `id` defeats the split between plain and wrapped.
- No notification sink. Persisting and serving exist now: `sinklib.DB` with `ArgPHI`
  (docs/10) and `sinklib.WriteJSON`/`WriteHTML` (docs/11), reached by reading with
  `Options{Grant: grant.Stored}` or `grant.Served`. The grant is not stored with the row, so
  the reader names it again on read-back (`sqlrow.PHIString`); a wrong choice is bounded by
  `grant.Served` and never reaches the log.
- `id` is logged as received, and FHIR logical ids are often MRNs (audit F2, known limit).
  The fix is to log a keyed pseudonym of the id instead, not a stricter shape.
- `sinklib.Clinician` no longer writes to stdout. `sinklib.Log` still does unless a destination is registered.
- `Sensitive` copies keep their policy: code can move a phone number into a name field of
  another struct. All fields here share one policy, so nothing is widened, but the type does
  not say which field it came from.
- Memory: the parsed tree holds raw strings inside the package for the duration of one call
  and is then garbage; nothing is zeroed.
- Timing and size side channels: the offset in an error reveals where parsing stopped.
- Other sources (HL7 v2, CSV, SQL scans) have no adapter.
- Runtime redaction of unexported struct fields is not covered here; `phi` tests own that,
  and printing a `Patient` is rejected by the checker, so it is not tested in this package.
