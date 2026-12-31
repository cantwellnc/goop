# labsync trial: adopting goop in a background worker

`examples/labsync` is a worker with no public HTTP API (only `/healthz`). It polls a FHIR server
for laboratory Observations, fetches each new subject's Patient, keeps both in SQLite through
goop's database sink, reads stored results back through `ingest/sqlrow` to detect changes, and
sends an alert through a `Notifier` interface when a result is abnormal. All data is synthetic.
Go 1.26.2, darwin/arm64, `modernc.org/sqlite` (pure Go). The checker is `github.com/cantwellnc/goop/cmd/phicheck` at
`ta-integrate` 365cb15, which includes the precision changes in docs/17. That build ran every
measurement here, so there is no before/after split.

| Package | Role | Lines (non-blank, non-comment) |
| --- | --- | --- |
| `internal/fhirlabs` | ingestion adapter (listed in `phicheck.json`): HTTP, retries, bundle paging, Observation decode, Patient via `github.com/cantwellnc/goop/ingest/fhir` | 376 |
| `internal/store` | `sinklib.DB` writes, `sqlrow` reads | 116 |
| `internal/worker` | sync loop, change detection, alerting, backoff | 123 |
| `internal/notify` | `Notifier`, PHI-free `Alert`, log and test notifiers | 40 |
| `cmd/labsyncd` | start-up: pseudonym key, `sql.Open`, health listener | 90 |
| tests and `internal/fakefhir` | httptest FHIR server, 11 tests | 432 |

Checks: `go test ./...` and `go test -race ./...` pass. `phicheck` on every package except the
canary exits 0. `ci/phi-gate.sh` passes from a copy outside the repository (see F12). goop's own
`go test ./...` passes.

## 1. First try

I wrote the service from the README and docs/10, 12, 16 and 18, compiled it and wrote the tests,
then ran the checker for the first time. 14 diagnostics, all PHI009, all in the adapter. The
canary's 6 are left out of the count.

| # | Where (first try) | Code | Verdict | Why |
| --- | --- | --- | --- | --- |
| 1 | `client.go:152` `fmt.Errorf("fhirlabs: patient: %w", err)`, err from `fhir.Read` | `%w` of `error` | **FP** | At run time it is always a `*fhir.Error`, which is clean. The static type is `error`. |
| 2 | `observation.go:133` `fmt.Errorf("bundle: %w", err)` after `json.Unmarshal` | `%w` of json error | TP | A json syntax error quotes a character of the input. |
| 3 | `observation.go:136` `%q` of `b.ResourceType` | string | TP | Sender text. |
| 4 | `observation.go:148` `entry %d: %w` of `decodeObservation`'s error | `%w` | TP | That error carries the ids, statuses and references quoted below. |
| 5 | `observation.go:161` `unexpected resource %s` | string | TP | Sender text. |
| 6 | `observation.go:164` `bad id %q`, w.ID | string | TP | An id that failed validation can be anything, a name included. |
| 7 | `observation.go:167` `observation %s: bad versionId`, w.ID | string | **FP** | w.ID was validated on the line above (restricted charset). |
| 8 | `observation.go:170:69` w.ID | string | **FP** | Same. |
| 9 | `observation.go:170:75` `bad status %q`, w.Status | string | TP | Unvalidated sender text. |
| 10 | `observation.go:174:70` w.ID | string | **FP** | Validated. |
| 11 | `observation.go:174:76` w.Subject.Reference | string | TP | The raw reference, which can carry an MRN. |
| 12 | `observation.go:196:70` w.ID | string | **FP** | Validated. |
| 13 | `observation.go:196:76` `%w` of the `strconv.ParseFloat` error | error | TP | `strconv` quotes the value: `parsing "6.4x"`. |
| 14 | `observation.go:199:65` w.ID | string | **FP** | Validated. |

**8 true positives, 6 false positives (43%).** Five of the six are one pattern: a validated plain
id, the same value logged elsewhere by design, is put in an ingestion error. The other is `%w` of
a sanitized error held in a variable of type `error`.

Three more findings on the first try, outside the checker:

- **The checker missed one first-try leak path,** documented as a limit. `decodeObservation`
  returned `json.Unmarshal`'s error unchanged (`return Observation{}, err`). It was only reported
  because the caller wrapped it (#4). Had the caller returned it unwrapped, the worker would have
  logged json's text.
- **Functional bug:** `TestRealisticPatientResource` failed. goop's `ingest/fhir` rejects any
  unknown key (`ingest/fhir/fhir.go:208`), and real servers send `meta`, `gender`, `active` and
  `text`. See G7.
- **Functional bug:** an Observation without a value is stored as NULL, and `sqlrow.PHIString`
  fails on NULL (`ingest/sqlrow/sqlrow.go:95`), so reading it back failed.

### Fixes (83 changed lines, about 30 minutes)

- The adapter's errors became `*fhirlabs.Error{Op, Reason, Field, Entry, Status, Attempts}`.
  `Field` is a constant path such as `"status"`. `decodeObservation` returns the failing field's
  name, and every message dropped the id. This fixed #2 to #14, true and false positives alike.
- `fhir.Read`'s error is kept in the unexported `kind` field for `errors.As`, and `Error()` does
  not print it (#1).
- `projectPatient` drops the Patient's top-level keys that `ingest/fhir` does not know before
  decoding (`client.go:213`).
- `COALESCE(value, '')` on read-back (`store.go:112`). `""` read back equals the zero `Sensitive`
  under `phi.Equal`, so a result without a value compares as unchanged.

The worker, store, notifier and main had **zero diagnostics on the first try.** The design work
was done before the code: which fields to seal, where to classify, and what an alert may carry.
The docs were enough to get that right without the checker.

## 2. Annotation burden

| Item | Count | Detail |
| --- | --- | --- |
| `phicheck.json` entries | 1 | `{"ingest": ["internal/fhirlabs"]}` |
| `phi:` struct tags | 0 | `DecodeJSON` did not fit (F4) |
| Grant choices | 1 grant, named in 2 places | `grant.Stored` in `fhirlabs.Client.grant()` (`client.go:77`) and `store.readGrant` (`store.go:22`). Nothing checks that the two match (F6). |
| `phi.New` calls | 2 | `observation.go` Subject and Value, both under the client's grant |
| CODEOWNERS lines | 8 | adapter, phicheck.json, cmd/, store, .phi-baseline, canary, workflows, go.mod/go.sum |
| Baseline entries | 0 | `.phi-baseline` is the empty header |
| Canary | 14 lines | copied from goop's `fixtures/canary` |
| CI workflow | 1 file | `ci/service/phi.yml` copied, with `PHI_CANARY` set |

**Lines of PHI plumbing compared with business logic** (production code, 745 lines):

| PHI plumbing | Lines |
| --- | --- |
| Sanitized adapter error type, reasons, `decodeErr`, `Unwrap` | 40 |
| Restricted-charset validation of plain fields (`restricted`, `idChar`, `unitChar`, status list) | 25 |
| `projectPatient` workaround for `ingest/fhir`'s strict schema | 20 |
| Sealed `Subject` twin of the plain patient id, only so `phi.Pseudonym` can be called (F2) | 3 |
| `token()` pseudonym helper, `phiArg` (zero to NULL), `readGrant`, placeholders | 18 |
| `SetPseudonymKey` and key loading in main | 7 |
| Classification moved into ingest because the value is sealed (`Range`, `Band`, `classify`, `DefaultRanges`) | 45, business logic forced into the adapter |
| **Total** | **about 160 (21%)**, including 45 lines of business logic that now sits under CODEOWNERS |

Most of the rest would be written anyway: HTTP with retries, paging, SQL, the loop. The SQL code
is no longer with `sinklib.Arg` and `sqlrow.Col` than it would be with plain `database/sql`.

## 3. API friction

| # | Friction | Where |
| --- | --- | --- |
| F1 | `sinklib.ArgPHI` takes only `Sensitive[string]`, so a numeric lab value is sealed as decimal text. The worker cannot compare it with a threshold. | `trusted/sinklib/db.go:53`; `observation.go:203` |
| F2 | `phi.Pseudonym` takes only a `Sensitive[string]`. FHIR ids are plain in `ingest/fhir` (`Patient.ID`), but docs/12 says to log a pseudonym of the id. So the adapter mints a sealed twin of every subject id. | `trusted/phi/compare.go:61`; `observation.go:25` |
| F3 | `ingest/fhir` rejects any unknown key, at any depth. Real Patients fail. | `ingest/fhir/fhir.go:208`; workaround `client.go:213` |
| F4 | `phi.DecodeJSON` cannot help. A JSON number decodes only into `Sensitive[float64]`/`[int64]`, which cannot be stored (F1), compared with a threshold, or converted. The adapter needs plain wire structs, as before docs/16. | `trusted/phi/json.go:57` |
| F5 | Classification (reference ranges) has to run in ingest, the last place that can see the value. Business logic ends up in CODEOWNERS-reviewed code, and the plain `Band` it returns leaks a coarse version of the value by design. | `observation.go:53`, `client.go:31` |
| F6 | The grant is chosen twice, at seal time and at read-back, and nothing ties the two together. A wrong read-back grant (`grant.Served`) is not reported. | `client.go:77`, `store.go:22` |
| F7 | PHI009 reports validated plain ids in ingest messages, 5 of the 6 first-try FPs. The rule cannot know a string passed validation. | first try, #7 to #14 |
| F8 | PHI009 reports `%w` of a variable of type `error` even when only clean types can reach it (`*fhir.Error`). | first try, #1 |
| F9 | `sqlrow.PHIString` fails on NULL, so optional PHI columns need `COALESCE`. And `ArgPHI` of a zero `Sensitive` is denied, so the writer maps zero to `ArgNull` with `phi.Equal(s, zero)`. | `ingest/sqlrow/sqlrow.go:95`; `store.go:77`, `store.go:112` |
| F10 | The doc comment on `SetPseudonymKey` says "start-up code (cmd/ or services/)". The rule is `package main`. | `trusted/phi/compare.go:46` |
| F11 | `modernc.org/sqlite` v1.64 needs go 1.26, and `go mod tidy` raised the service's `go` line from goop's 1.24. Harmless, but the version a service picks is not goop's. | `go.mod` |
| F12 | `ci/phi-gate.sh` refuses `replace github.com/cantwellnc/goop => ../..`, which is correct, because it is inside the repository. So an example inside goop's repository cannot run the gate in place. I ran it from a copy outside the repository with an absolute replace. | `ci/phi-gate.sh:40` |
| F13 | docs/17 allows passing a `Sensitive` through a module-local interface, so `Notifier.Notify(ctx, Alert{Subject: s})` is now clean (control C2). But no implementation can deliver it to a pager (no `Reveal`, no sink), so the permission does not help notifications. | G1 |

## 4. Mutation results

`trial/run.py` and `trial/mutants.py` were copied from branch `phi-journey-trial`. In the copy,
the canary is excluded and `go test ./...` runs as well. Results are in `trial/results.md` and
`trial/results.json`, and each patch is in `trial/mutants/`. To reproduce:
`go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck && python3 trial/run.py /tmp/phicheck`.

| Mutant | Leak | Checker | Tests |
| --- | --- | --- | --- |
| 01 slog with patient id and value | id | **caught** PHI001 | pass |
| 02 sinklib.Log the plain FHIR patient id | id | missed | **fail** (log scan) |
| 03 adapter adds plain `RawValue`; worker logs it | value | missed | **fail** |
| 04 `log.Printf("%+v", obs)` | id | **caught** PHI001 | pass |
| 05 SQL error wrapped with the MRN (Sensitive) | id | **caught** PHI001 | pass |
| 06 SQL error wrapped with the bound plain id | id | missed | pass |
| 07 SQL text built with Sprintf of the value, logged | no ([PHI]) | **caught** PHI001 | pass |
| 08 upstream body in the retry error (ingest) | body | **caught** PHI009 ×2 | fail |
| 09 body kept in a `Detail` field of the adapter's `*Error` | body | missed | **fail** |
| 10 request URL in a retry log (ingest) | URL | **caught** PHI009 | pass |
| 11 `%w` of the transport `*url.Error` | URL | **caught** PHI009 ×2 | pass |
| 12 bad `status` value put in `*Error.Field` | sender text | missed | **fail** |
| 13 `subject.display` (a name) stored in a plain column | name | missed | pass |
| 14 `ArgString(fmt.Sprint(family))` | no ([PHI]) | **caught** PHI001 | pass |
| 15 `database/sql` `QueryRow.Scan` of family in the store | name | **caught** PHI007 | pass |
| 16 `sqlrow.String` on the family column, then logged | name | missed | **fail** |
| 17 Alert holds Subject; `Text()` does `fmt.Sprint` | no ([PHI]) | **caught** PHI001 | pass |
| 18 Alert holds the plain `subject.display` | name in SMS | missed | **fail** |
| 19 `Alert.Patient` = plain id, not the token | id | missed | **fail** |
| 20 compare with `phi.Reveal` | value now plain | **caught** PHI003 ×2 | pass |
| 21 compare with `fmt.Sprint` | no (and never detects a change) | **caught** PHI001 ×2 | pass |
| 22 `phi.Pseudonym(value)` as a value fingerprint | value, invertible by guessing | missed | pass |
| 23 `phi.New` in the worker to pseudonymize the id | forgery | **caught** PHI005 | pass |
| 24 `json.Marshal(obs)` into a log field | id | **caught** PHI001 | fail |
| C1 control: `sinklib.PHI("value", o.Value)` (withheld) | none | clean ✓ | pass |
| C2 control: local interface method taking `Sensitive` | none | clean ✓ | pass |

**Checker: 14 of 24 caught (58%). Controls 2/2 clean.** Every miss is a plain string. Each one
either comes from input that ingest left unsealed (03, 09, 12, 13, 18) or is a plain identifier
(02, 06, 19), plus one value laundered through `Pseudonym` (22) and the documented
`sqlrow.String` gap (16). Of the 14 caught, 6 would not have leaked at run time (`[PHI]` is
printed). Those reports are still correct: the code is wrong.

**The service's own tests caught 7 of the 10 checker misses.** They scan every log line, alert and
error for the synthetic names, MRNs, ids and values. Checker and tests together catch 21 of 24.
Missed by both: **06** (the plain id in a SQL error, which no test triggers), **13** (a name in a
plain DB column) and **22** (the pseudonym of a value). The tests only cover what the synthetic
data and the triggered paths cover, so they do not replace the checker.

## 5. goop gaps found (none fixed here; goop's code is unchanged)

**G1. No notification sink.** goop has no `phi.Sink` and no `sinklib` function for SMS, pager,
queue or e-mail, and `ingest/grant` has no grant that admits one. So an alert cannot say who the
patient is or what the value was. What labsync does instead: `notify.Alert` is all plain (a
`phi.Pseudonym` token, the observation id, the LOINC code, the band). It goes through a
`Notifier` interface, and the clinician opens the chart in the clinical UI. This is a "pull"
notification. The checker was not bypassed: no `Reveal`, no trusted helper, no service-local
`trusted/`. Minimal repro of what a real pager integration needs:
```go
type SMS struct{ send func(to, body string) error }
func (s SMS) Notify(_ context.Context, a Alert) error { return s.send(oncall, "K+ critical: "+fmt.Sprint(a.Name)) } // PHI001; and it would print [PHI]
```
Needed: a reviewed `SinkNotification` with a grant (for example `grant.Paged`) and a `sinklib`
sender whose transport is registered at start-up, like `SetClinicianUI`.

**G2. Plain fields of ingest output are not policed** (mutants 03, 13, 18). Repro, in an ingest package:
```go
type Observation struct{ SubjectDisplay string }
o.SubjectDisplay = w.Subject.Display // clean; a name now flows anywhere as a string
```
The rule that ingest output keeps plain fields in a restricted charset is enforced only by
review (docs/12, checklist item 4). A checker rule could require that exported plain `string`
fields of ingest-package types are assigned only from constants, enums or a validated-charset
function.

**G3. Ingestion error types can be filled from input** (mutants 09, 12). PHI009 checks calls
only, and `Error` methods of ingestion types are trusted. Repro, in ingest:
```go
return &Error{Field: "status " + w.Status}     // clean
last = &Error{Detail: string(body)}            // clean; Error() prints Detail
```
Possible fix: in ingestion packages, apply PHI009's argument test to field values in composite
literals (and assignments) of error types declared there.

**G4. Plain identifiers outside ingest** (mutants 02, 06, 19). `fmt.Errorf("select patient %s: %w", id, err)`
in a non-ingest package is clean, and so is `sinklib.Str("patient_id", o.PatientID)`. This is
audit F2, a known limit. labsync's convention is to log only `token(o.Subject)`, and only its
tests enforce that.

**G5. `phi.Pseudonym` accepts any `Sensitive[string]`**, including low-cardinality measurements
(mutant 22). `phi.Pseudonym(o.Value)` is clean, and with the key, a few hundred guesses recover a
potassium value. docs/16 warns about this, but nothing enforces it. Possible fix: the sealer
marks values as pseudonymizable (a grant bit or a kind), and `Pseudonym` refuses the rest.

**G6. `sqlrow.String` on a PHI column** (mutant 16). Documented in docs/10, and confirmed here.

**G7. `ingest/fhir` rejects real Patient resources.** Unknown keys at any depth fail the read:
top-level `meta`, `gender`, `active`, `text`, and nested `name[].period` and
`identifier[].assigner`. labsync drops unknown top-level keys before decoding (`projectPatient`).
Nested ones still fail, as `TestPatientDecodeErrorKeepsFHIRReason` pins:
`{"resourceType":"Patient","id":"p1","name":[{"family":"X","period":{}}]}` gives
`ReasonUnknown`. A worker that syncs from a production FHIR server would fail on most patients.

**G8. No Observation adapter, and no storable numeric PHI.** goop's FHIR support covers only Patient.
`Sensitive[float64]` has no `ArgPHI` variant, and `DecodeJSON` cannot seal a JSON number as a
string. So every labs integration writes its own wire structs and its own sealing, which is the
code where G2 and G3 live.

**G9. The gate's replace check is skipped under a `go.work`.** Run with a `go.work` (`use .`,
`use ../..`), `go list -m … goop` reports no replace, so the in-repository check passes
silently ("phi-gate: using goop" with no target). The run still failed (exit 2) only because
`go list -m` then lists several modules and the package paths broke. That is fail-closed by
accident, with a confusing message. Repro: in `examples/labsync`, write that go.work and run
`PHI_CANARY=internal/phicanary BASE_REF= bash ../../ci/phi-gate.sh`. Possible fix: the gate
refuses to run when `go env GOWORK` is not `off` or empty, or checks `go list -m -f '{{.Dir}}' goop`
against the repository root instead of `.Replace`.

**G10. Errors outside sinklib/sqlrow are unchecked once they exist.** The worker logs
`err.Error()` for errors from the store and the adapter. That is safe only because both
construct clean errors. `sinklib.DB.Exec` without a PHI argument returns the driver's error
unchanged (docs/10, decision 5), so `HasPatient`'s plain-id query error could quote the id, if
the driver quoted it. modernc's SQLite does not, but this was not tested.
