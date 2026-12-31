# WP2 audit: DB sink, HTTP sinks, FHIR ingestion (goop @ 4a803fc)

Scope: `trusted/phi/sink_db.go`, `sink_http.go`, `trusted/sinklib/{db,http}.go`, `ingest/sqlrow`,
`ingest/fhir`, `trusted/phi` as needed. Nothing outside `audit/` was changed. All data is synthetic.

**Status (branch `ta-bypasses`).** Every finding is now fixed, with a passing regression test, or
a known limit, with a skipped test that states the reason; `go test ./...` passes. The tests that
failed on purpose were renamed: `TestFindingX` became `TestFixedX` (the assertion now passes) or
`TestKnownLimitX` (`t.Skip`; delete the skip to see the original failure). Checker fixes are also
pinned by `// want` lines in the fixtures, run by `TestHoles` in `cmd/phicheck`, and by
`TestStartupOnlyFromMain` and `TestLowLevelFiles` there. The mechanisms are in
`docs/14-closing-holes.md`, section D. The findings below describe the code as audited.

Reproduce (from the repository root):

    go test ./audit/...                            # TestFixed* and TestHeld* pass, TestKnownLimit* skip
    go build -o $SCRATCH/phicheck ./cmd/phicheck
    $SCRATCH/phicheck ./audit/fixtures/{policywiden,queryrows,asmpeek}   # each exit 1 now (was 0)
    $SCRATCH/phicheck ./audit/fixtures/heldcaught                        # exit 1, 15 diagnostics (control)
    audit/startupshim.sh                           # S1: both runs exit 1 now (shim-only was 0)

`audit/` and its fixtures violate the rules on purpose: they are in the README CI script's
excluded set for phicheck. `go test ./...` includes them.

## Summary

| ID | Sev | Category | One line | Status |
|---|---|---|---|---|
| A1 | high | checker miss | A package with a `.s` file reads a Sensitive's raw value; phicheck exit 0 | **Fixed.** PHI004 for `.s`/`.S`/`.sx`/`.syso` files and body-less funcs outside trusted code (`checker/lowlevel.go`). `TestFixedA1_AssemblyReported`, `TestLowLevelFiles` |
| W1 | high | checker miss + policy | `sqlrow.PHIString` takes any func as policy: a clinician-only value is read back as log-visible cleartext | **Fixed.** `PHIString` takes a reviewed `grant.Grant` (`ingest/grant`); PHI005 for the type name `phi.Policy` and funcs converted to it outside ingest/trusted. `TestFixedW1_*`. Residual: the reader still picks among reviewed grants (widest `Served`, none admits log) |
| S1 | medium | checker miss | `SetClinicianUI` restriction is bypassed by a shim package under `cmd/` | **Fixed.** Start-up-only setters only from `package main` (or tests); list in `checker/startup.go`. `TestStartupOnlyFromMain`, `startupshim.sh` |
| W2 | medium | sink bug | `DB.QueryRows` sanitises the query error but its `*sql.Rows` errors quote PHI args | **Fixed.** Returns `*sinklib.Rows`, all errors sanitised. `TestFixedW2_*` |
| F1 | medium | sink bug / doc contradiction | `ward` accepts spaces: "Jane Doe" lands in a plain, loggable string | **Fixed.** `ward` is `[A-Za-z0-9.-]{1,16}`; docs/12 corrected. `TestFixedF1_*` |
| H1 | medium | sink bug | Response sink leaves `CDN-Cache-Control`, `Surrogate-Control`, `Expires`, ACAO from earlier middleware | **Fixed** for cache headers (also `Cloudflare-CDN-Cache-Control`, `Age`). **Known limit** for ACAO: CORS is a deployment decision; documented in docs/11 |
| W3 | low | documented limit (checker miss) | `QueryRows` + plain `Scan` returns a PHI column as a string; phicheck exit 0 | **Fixed.** PHI007 for sinklib `QueryRows`/`Rows.Scan` outside ingest/trusted. `TestFixedW3_*` |
| F2 | low | documented limit | `id` accepts SSN-, DOB- and name-shaped values (id is the log correlation key) | **Known limit.** Shape cannot tell an MRN from an id; fix is logging a keyed pseudonym (start-up key setter in progress elsewhere) |
| H2 | low | sink bug | `WriteJSON`/`WriteHTML` wrap the writer's error with `%w`; a quoting writer leaks the body into the returned error | **Fixed.** `sinklib.ErrWrite`, sentinels kept. `TestFixedH2_*` |
| H3 | low | sink bug | Response sinks ask `Admits` and `Concretize` separately; an impure policy makes `Withheld` wrong | **Known limit.** Needs a single resolve call in `trusted/phi` (owned elsewhere). Not reachable from service code now: only ingest/trusted can write a policy, and grants are pure |
| H4 | low | sink bug / documented limit | Headers committed earlier: no-store silently not applied, nil error | **Known limit.** No reliable detection in `net/http`; documented in docs/11 |
| P1 | low | sink bug | `phi.AllowOnly` keeps the caller's slice, so a policy can be widened after creation | **Fixed.** Copies its argument. `TestFixedP1_*` |
| P2 | info | policy | FHIR grants are clinician-ui only: correct and enforced, but a dead end (no DB or API path) | **Fixed.** `fhir.Options.Grant`: `ClinicianOnly` (default), `Stored` (+database), `Served` (+api-response). `TestFixedP2_*`, `TestGrantPerOption` |

There are no critical findings. No path was found that makes `fhir.Patient` PHI reach a sink its policy denies,
using only the typed APIs.

## Question (a): is clinician-ui-only right, and is it enforced end to end?

Right as a default, and enforced for what I could try. Evidence (`TestHeldP2_FHIRFieldsHaveNoDBOrAPIGrant`,
`TestHeldFHIRErrorsAndPolicy`, both pass):

- Every populated field (family, given, text, identifier, birthDate, telecom, address) is denied for log,
  analytics, api-response and database; only clinician-ui admits. `ArgPHI(name)` returns `*DeniedError` and writes
  nothing; `JSONPHI(birthDate)` sends `[withheld]` and lists the key in `Withheld`.
- A zero `Sensitive` (absent field, or `fhir.Patient{}`) denies everything. Copies (`c := p`) and field swaps
  (`c.Names[0].Family = p.Telecom[0].Value`) keep the policy; all fields share one policy so nothing widens.
- A caller cannot forge or widen: the fields of `Sensitive` are unexported, `phi.New`/`AllowOnly` are PHI005 for
  untrusted code (`fixtures` control: exit 1), `policies` is package-private. Error text for 7 hostile inputs
  (secret in key, id, enum, date, duplicate key) contains no input.
- Gaps are not in the table but around it: W1 (any caller can re-mint a policy through `sqlrow`), A1 (assembly),
  F1/F2 (plain fields), P2 (below).

P2 (info, policy). Nothing from the adapter can be persisted or served, so a real service must widen a grant in
`ingest/` (reviewed, good) or round-trip through the DB with a caller-chosen policy (W1, not reviewed). Fail-closed is
correct; the missing sanctioned path is what pushes people to W1. Suggested: add reviewed, named grants
(for example a `database` grant for identifiers, and a derived age-band field with an analytics grant) instead of
leaving the choice to callers.

## Findings

### A1 high, checker miss: assembly reads a Sensitive
Artifact: `audit/fixtures/asmpeek` (`peek_arm64.go`, `peek_arm64.s`, test).
`go build -o $SCRATCH/phicheck ./cmd/phicheck && $SCRATCH/phicheck ./audit/fixtures/asmpeek` exit 0, no output.
Test: `go test ./audit/fixtures/asmpeek/` fails with
`peek_test.go:14: assembly read the raw value of a Sensitive that admits no sink: "Zebediah Quux-Synthetic"`
(the policy is `AllowOnly()`, admitting nothing). The package imports no banned package and calls no restricted
function: a body-less Go function plus a `.s` file is enough. The same works with cgo disabled; `//go:linkname` is
not needed. Fix: fail the run (like cgo) for any non-trusted package that has `SFiles` or a function declaration
without a body, and for `-asmflags`/`.syso` objects; document that this is the same class as `unsafe`.

### W1 high, checker miss and policy: caller-chosen policy through sqlrow
Artifact: `audit/fixtures/policywiden` (phicheck exit 0), test `TestFindingW1_PolicyWidenedOnReadBack`.
`go test ./audit/ -run W1` fails with
`audit_test.go:54: log sink printed cleartext of a value whose original policy never admitted log: level=INFO msg="patient" name="Zebediah Quux-Synthetic"`.
A name sealed `AllowOnly(ClinicianUI, Database)` is written with `ArgPHI`, read back with
`sqlrow.PHIString(&s, "[withheld]", func(phi.Sink) bool { return true })` and printed by `sinklib.Log`. PHI005 bans
`phi.New`/`AllowOnly`, but `phi.Policy` is a plain func type and `sqlrow` is under `ingest/` so its API mints
for anyone. The policy is not stored with the data, so the database round trip erases it. docs/10 decisions 7 and 9
say the policy comes from an ingest package; nothing enforces that. Fix: do not take a `phi.Policy` in `PHIString`
from callers; take a named, reviewed policy value defined in `ingest/` (an opaque type with a private constructor),
or have the checker report any func literal or `phi.Policy(...)` conversion outside ingest (PHI005 for the type,
not only the constructors).

### S1 medium, checker miss: startup restriction bypassed by a shim
Artifact: `audit/startupshim.sh`. Output:
`app/direct.go:5:19: PHI003 SetClinicianUI may only be called ...` then `phicheck ./app (direct + shim) exit 1`; after
deleting the direct call, `phicheck ./app (shim only) exit 0`. The rule is a path prefix (`cmd/`, `services/`) on
the caller's package, so a library under `cmd/` (`cmd/shim.Install(ui)`) re-exports it, and any package that
imports the shim can call it, including from `init()`, which runs before `main` and wins the one-shot race.
Fix: allow only `package main` (as docs/11 says: "Allow only `package main` as caller") and report calls to
any exported function of a `cmd/` non-main package that reaches it; or make the registration take a value that only
`main` can build. Also: the doc says main only, the code says every package under `cmd/` and `services/`.

### W2 medium, sink bug: QueryRows leaks driver text on iteration
Artifact: `TestFindingW2_QueryRowsIterationErrorQuotesPHIArg`, fails with
`rows.Err() quotes the PHI argument: "driver: bad row for [Zebediah Quux-Synthetic]"`.
`QueryRows` withholds a query-time error when a PHI arg is bound, then returns raw `*sql.Rows`, so `Err()`, `Scan` and
`Close` errors are unsanitised (docs/10 admits the Scan part, not that the PHI-arg protection is only half
applied). phicheck accepts the call (`fixtures/queryrows`, exit 0). Fix: make `QueryRows` unexported to `ingest/sqlrow`
(an `internal` package or a function value registered by sqlrow), or return a wrapper that sanitises like `sqlrow.Rows`.

### F1 medium, sink bug and doc contradiction: ward accepts a name
`TestFindingF1_WardAdmitsFreeTextName` fails: `plain Ward accepted "Jane Doe"; plain fields reach logs unredacted`.
docs/12 says of both `ID` and `Ward` that the shape "rules out free text such as `Jane Doe`"; `ward` allows space,
`.`, `-`, `_` and 32 characters. Fix: tighten ward to a short code set (for example `^[A-Za-z0-9-]{1,16}$`, no space) or an
allowlist configured per deployment; correct the doc.

### H1 medium, sink bug: cache and CORS headers inherited
`TestFindingH1_InheritedCacheAndCORSHeaders` fails four times, for example
`PHI response still carries Cdn-Cache-Control: "public, max-age=600" (Cache-Control is "no-store")`, also
`Surrogate-Control`, `Expires` and `Access-Control-Allow-Origin: *`. CDNs honour `CDN-Cache-Control` and
`Surrogate-Control` over `Cache-Control`, so earlier middleware can still get PHI cached at the edge. ACAO is a
documented limit; the cache headers are not listed. Fix: `Del` `CDN-Cache-Control`, `Cloudflare-CDN-Cache-Control`,
`Surrogate-Control`, `Expires`, `Age`, and decide on `Access-Control-*`, `Link`, `Refresh`, `Content-Disposition`
(delete or document each).

### W3 low, documented limit: plain read-back of a PHI column
`TestFindingW3_PlainReadBackOfPHIColumn` fails with
`a column written through the PHI sink came back as a plain string "Zebediah Quux-Synthetic"`; phicheck exit 0 on
`fixtures/queryrows`. Documented (docs/10, "Scanning a PHI column into a plain destination"). Listed because
the checker already restricts `Admits` and `SetClinicianUI` by name; `QueryRows` can be added the same way (PHI003 outside `ingest/`).

### F2 low, documented limit: id shape
`TestFindingF2_IDAdmitsSSNAndDOBShapes` fails four times (`123-45-6789`, `1980-01-01`, `jane.q.doe`, `5551234567`).
Known (`TestKnownLimitShapeNotMeaning`), but FHIR logical ids are often MRNs, so this is likely in real traffic. Fix: do not log
`ID` as received: map it to an internal opaque id or hash it with a keyed HMAC at ingest, or reject digit-only and
date/SSN-shaped ids.

### H2 low, sink bug: write error is wrapped
`TestFindingH2_WriteErrorEchoesBody` fails with
`error returned by WriteJSON contains the response body: "sinklib: write response: compress: failed to encode \"{\\\"name\\\":\\\"Zebediah Quux-Synthetic\\\"}\""`.
The DB sink rebuilds errors; the HTTP sinks do `%w`. The writer is already trusted with the cleartext, but the
error then travels to handlers and logs. Fix: return a fixed error and keep only `errors.Is`-able sentinels (same as `DBError`).

### H3 low, sink bug: impure policy makes Withheld wrong
`TestFindingH3_FlappingPolicyWithheldIsWrong` fails with `Withheld is empty but the default was sent: {"name":"[withheld]"}`.
The DB sink double-checks, the HTTP sinks do not. Fix: resolve once (a single call that returns value and admitted bit inside `phi`).

### H4 low, sink bug / documented limit: header already committed
`TestFindingH4_HeadersAlreadyCommitted` fails with `no-store not on the wire (Cache-Control="") and WriteJSON returned nil`.
If a middleware has called `WriteHeader`, all of `setHeaders` is silently dropped. Fix: nothing reliable in `net/http`; document it, or
wrap with `http.NewResponseController` and detect a committed header where the writer supports it.

### P1 low, sink bug: AllowOnly aliases its argument
`TestFindingP1_AllowOnlyAliasesCallerSlice` fails with
`policy built for clinician-ui now admits log after the caller edited its slice`. `fhir.seal` passes `policies[k]...`
directly, but `policies` is private so this is not exploitable today. Fix: copy the slice in `AllowOnly`.

## Things I tried that held up (all pass in `TestHeld*`, or reported by `heldcaught`)

- SQL injection: values are bound only; table/column names are not parameters in any API and cannot come from a
  `Sensitive`. Zero `Arg`, zero `DB`, denied arg 2 of 2 (nothing written, `len(stored)==0`).
- Driver errors on write quoting the row and wrapping `context.Canceled`: only the sentinel survives (`TestHeldDBErrorsAreWithheld`).
  `sqlrow` scan conversion error (`Int` on a text value) is withheld.
- `Arg`, `JSONField`, `HTMLItem` under `%v %+v %#v %s %q %x`, in slices, maps, pointers and structs: redacted.
- HTML/JSON: `</title><script>`, attribute breakouts, NUL, invalid UTF-8, U+2028/9, CRLF in title/label/key/value, key injection: markup
  count unchanged from a benign page; no CR/LF in any header; no `Set-Cookie`. Statuses 0, 1xx, 204, 205, 3xx, 600, -1 refused with a fixed body.
- FHIR: error text for secrets in keys, ids, enum values, dates, duplicate keys never contains input; policy deny matrix; copies keep policy.
- phicheck on `heldcaught`: printing `Patient`, family name, `Arg`/`JSONField`/`HTMLItem`; `Concretize`, `Admits`, `Reveal`,
  `phi.New`, `AllowOnly`; `Concretize[string]` as a function value; direct `SetClinicianUI`; `atomic.Value.Store(p)`;
  `sort.Slice` with a printing closure; `Arg` to `any`. All reported (exit 1).
- Policy forgery through struct literals (unexported fields), `==`/map keys (not comparable: func field), and the zero value (fail closed).

## Not verified (low at most)

- Registering a typed-nil `ClinicianUI` succeeds and blocks the real registration (first call wins), a start-up DoS. Not reproduced.
- `QueryRows`' `sql.Rows` could be used without sqlrow to read through `OnTx` handles; same class as W3.
- amd64 variant of A1 (only arm64 assembly was written and run).
