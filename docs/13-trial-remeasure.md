# Trial re-measurement on the new sinks (WP1)

> **Note (added later).** These numbers were measured on `track-a` 4a803fc, before PHI007
> (`database/sql` `Scan`) and PHI008 (request body) existed. On the checker with those rules,
> `trial/draft` gains 3 diagnostics (two PHI007, one PHI008) and `trial/draft2` gains one PHI008
> (`api.go:58`, `trial2.Decode(r.Body)` outside ingest). The trial's ingest packages have since
> moved from `ingest/trial` and `ingest/trial2` to `trial/ingest/trial` and `trial/ingest/trial2`,
> so that `ingest/` holds only reusable adapters and the adoption tests can copy it; run the
> checker on the trial with `-ingest=github.com/cantwellnc/goop/ingest,github.com/cantwellnc/goop/trial/ingest`. The re-measurement on the
> precision changes is in `docs/17-precision.md`.

Question: the first trial (`docs/09-track-a-trial.md`) reported 37 diagnostics on the draft
service and a 46 to 59 percent false-positive rate, and listed the sinks it was missing. The
database sink (`docs/10`), the HTTP response sinks (`docs/11`), the FHIR adapter (`docs/12`) and
several checker changes now exist. What does the same service look like on them?

All data is synthetic. Go 1.26.2, darwin/arm64. Checker: `cmd/phicheck` built from branch
`wp1-trial` (based on `track-a` 4a803fc) with `go build -o <dir>/phicheck ./cmd/phicheck`.
Nothing under `checker/`, `cmd/phicheck`, `trusted/`, `.phi-baseline` or any existing fixture was
edited. No `//phi:` suppression was added.

## Method

1. Brought `trial/` and `ingest/trial/` from `track-a-trial` with `git checkout track-a-trial -- trial ingest/trial`.
2. Ran the built checker on `./trial/draft/...` unchanged (appendix A: 29 diagnostics).
3. Wrote `trial/draft2/` (new; `trial/draft` is kept for comparison; `trial/adapted` and
   `trial/misses` are untouched) plus one new ingest package, `ingest/trial2`.
4. Ran the checker on `./trial/draft2/... ./ingest/trial2` (appendix B: 9 diagnostics).
5. Classified every diagnostic by reading the flagged line (categories below).
6. Ran the checker on each of the nine `trial/misses/*` packages (appendix C).
7. `go test ./trial/...` passes.

What was rewritten, and what was deliberately not:

| Draft site | draft2 |
| --- | --- |
| `database/sql` bind (5) and `Scan` (5), own `dbsink` calling `phi.Concretize` | `sinklib.OnDB`, `ArgString`/`ArgPHI`, `sqlrow.Query` + `sqlrow.PHIString` with policies from `ingest/trial2`. `dbsink` is not carried over |
| `json.NewEncoder(w).Encode(p)` (2), `html/template` (1), `Fprintf` of MRN (1) | `sinklib.WriteJSON` and `sinklib.WriteHTML` |
| `slog.Info`, `slog.Debug`, `log.Printf`, `fmt.Errorf` with a patient (2) | `sinklib.Log` with `Str("id", ...)`; the `Errorf` calls are gone |
| Decoder (`ingest/trial`, wraps `encoding/json` and `time` errors) | `ingest/trial2.Decode`: every error is one of three static sentinels. This fixes the `parseerror` pattern in the service |
| `ingest/fhir` | **Not used by the service.** See "FHIR" below |
| `RWMutex`, `slices.SortFunc/DeleteFunc` | unchanged; no longer reported by the current checker |
| `mux.Handle(server)`, `context.WithValue`, `sync.Map.Store`, `append` of a PHI-bearing error, `Repository` interface, `*Memory` stored as `Repository` | **kept as written** so the checker is measured on the same idioms. Rewriting them to avoid the diagnostics would be loosening the test |

Policy choices in `ingest/trial2` are mine, not a requirement of the sinks: name, MRN and
diagnosis admit clinician UI, database and API response; birth date and phone admit clinician UI
and database only (so JSON shows them as `[withheld]`).

### FHIR

`ingest/fhir` does not fit this service, shown by `TestFHIRDoesNotFitTrialService`:

- It rejects the trial's resource shape: the trial puts ward and diagnosis in an `extension` array,
  and `fhir.Read` fails with `unknown field` (it has no `diagnosis` at all).
- A conforming resource is sealed for the clinician UI only. Passing its values to
  `sinklib.DB.Exec` returns `*sinklib.DeniedError`, so a service that stores or serves FHIR values
  has to widen the policy table in `ingest/fhir` (a trusted-area change I did not make).

So `ingest/trial2` has its own decoder. It is not claimed to be as hardened as `ingest/fhir`
(no depth/size limits beyond a 256 KiB reader limit, `encoding/json` underneath).

## Counts

| | Original (`docs/09`, then) | `trial/draft` on current checker | `trial/draft2` on current checker |
| --- | --- | --- | --- |
| Diagnostics | 37 (39 after later fixes) | 29 | 9 |

Of the 29 draft diagnostics, 20 are gone because a sink or a rewrite replaced the code (5 bind, 5 scan,
the `dbsink` Concretize, 2 JSON `Encode`, 1 template, 1 `Fprintf`, 3 logging calls, 2 `fmt.Errorf`). The
9 left are 9 of the draft's 29 constructs, kept as written; draft2 adds none. `ingest/trial2` has no diagnostics.

## Classification

Categories:

- **Real leak**: PHI would reach an untrusted output at run time. None, in either version
  (`TestDraftDiagnosticsDoNotLeak`, `TestDraft2EndToEnd`).
- **Correct flag**: the rule applied as intended. In the draft this includes logging and error
  calls that print `[PHI]` today only because `Sensitive` redacts itself, and bind/scan/JSON/HTML
  code that had no safe way to be written. Also a flag where a plausible output path exists in the code.
- **Interface friction**: PHI passed to a module-local interface method, or converted to a
  module-local interface type. The code is checked on both sides, the callee is known in the program.
- **True false positive**: as written nothing is output, and I see no safe-design reason for the rule to fire.

### draft2 (9 diagnostics)

| # | file:line | Code | Construct | Class | Reason |
| --- | --- | --- | --- | --- | --- |
| 1 | `trial/draft2/api/api.go:28` | PHI001 | `mux.Handle(..., s)` where `*Server` holds a `map[string]Patient` cache | True false positive | `ServeHTTP` writes `ok`; `net/http` only calls it. Judgement call: the server's unexported cache would print raw under `%v`, but nothing in `net/http` formats a handler |
| 2 | `trial/draft2/api/api.go:41` | PHI001 | `context.WithValue(ctx, ctxKey{}, p)` | True false positive | Value is read back by one handler; `valueCtx.String` prints the type name, not the value. Judgement call: the value is now in an `any` that later code could print unflagged |
| 3 | `trial/draft2/api/api.go:65` | PHI001 | `s.Repo.Save(ctx, p)` | Interface friction | `Repository` is a module-local interface |
| 4 | `trial/draft2/jobs/reminders.go:70` | PHI001 | `j.Notify.Remind(ctx, p)` | Interface friction | `Notifier` is a module-local interface |
| 5 | `trial/draft2/jobs/reminders.go:71` | PHI002 | `append(errs, &ReminderError{p, err})` to `[]error` | Correct flag | The error type embeds a patient and has its own `Error()`; `Once`'s result reaches `sinklib.Log(err.Error())` in `Run`. Erasing to `error` hides the type from the checker. Another reviewer could call it a false positive, since `Error()` uses only the ID |
| 6 | `trial/draft2/jobs/reminders.go:74` | PHI001 | `j.sent.Store(p.ID, p)` | True false positive | In-memory map, nothing printed. Same `any` judgement call as #2 |
| 7 | `trial/draft2/patientd/main.go:27` | PHI002 | `Repo: store` (`*Memory` to `Repository`) in a struct literal | Interface friction (conversion form) | Not a method call, but the same cause. `*Memory` keeps patients in an unexported field, which `fmt` prints raw |
| 8 | `trial/draft2/patientd/main.go:28` | PHI002 | `Repo: store` in `jobs.Reminders` | Interface friction (conversion form) | same |
| 9 | `trial/draft2/repo/repo.go:97` | PHI002 | `var _ Repository = (*Memory)(nil)` | Interface friction (conversion form) | same; this one is a compile-time assertion |

| Category | Count |
| --- | --- |
| Real leak | 0 |
| Correct flag | 1 |
| Interface friction | 5 (2 method calls, 3 conversions) |
| True false positive | 3 |
| Total | 9 |

False-positive rate = true false positives / all diagnostics:

- Interface friction **not** counted as false positive: 3 / 9 = **33%**.
- Interface friction counted as false positive: (3 + 5) / 9 = **89%**.
- Counting only the two method-call frictions: 5 / 9 = 56%.

The 9 are the same constructs as in the draft, so the rate is high because everything the sinks
could replace was replaced and what remains is what no sink can express: in-memory structures
and dependency injection.

### draft (29 diagnostics, current checker) and what became of each

| # | file:line | Construct | Class | In draft2 |
| --- | --- | --- | --- | --- |
| 1 | `api/api.go:35` | `mux.Handle(server)` | True false positive | remains (#1) |
| 2 | `api/api.go:48` | `context.WithValue` | True false positive | remains (#2) |
| 3 | `api/api.go:60` | `Repo.Save` | Interface friction | remains (#3) |
| 4 | `api/api.go:64` | `slog.Info(..., "patient", p)` | Correct flag | `sinklib.Log` with id and ward |
| 5 | `api/api.go:67` | `Encode(p)` on create | Correct flag | `WriteJSON` |
| 6 | `api/api.go:81` | `Encode(p)` on get | Correct flag | `WriteJSON` |
| 7 | `api/api.go:82` | `fmt.Errorf("encode %v", p)` | Correct flag | removed |
| 8 | `api/api.go:92` | `template.Execute(w, p)` | Correct flag | `WriteHTML` |
| 9 | `api/api.go:96` | `Fprintf(w, ..., p.MRN)` | Correct flag | `WriteHTML` row |
| 10 | `dbsink/dbsink.go:15` | `phi.Concretize` in app code | Correct flag | `sinklib.DB` |
| 11 | `jobs/reminders.go:70` | `log.Printf("%v", p.Phone)` | Correct flag | `sinklib.Log` with id |
| 12 | `jobs/reminders.go:71` | `Notify.Remind` | Interface friction | remains (#4) |
| 13 | `jobs/reminders.go:72` | `append` `*ReminderError` to `[]error` | Correct flag | remains (#5) |
| 14 | `jobs/reminders.go:75` | `sync.Map.Store` | True false positive | remains (#6) |
| 15, 16 | `patientd/main.go:29,30` | `*Memory` to `Repository` | Interface friction (conversion) | remains (#7, #8) |
| 17 to 21 | `repo/repo.go:33` (x5) | `ExecContext` args | Correct flag | `sinklib.DB.Exec` |
| 22 | `repo/repo.go:35` | `fmt.Errorf("%+v", p)` | Correct flag | removed |
| 23 to 27 | `repo/repo.go:44` (x5) | `Row.Scan(&Sensitive)` | Correct flag | `sqlrow.PHIString` |
| 28 | `repo/repo.go:79` | `*Memory` as `Repository` | Interface friction (conversion) | remains (#9) |
| 29 | `repo/repo.go:87` | `slog.Debug(..., p)` | Correct flag | `sinklib.Log` with id |

Draft totals: real leak 0, correct flag 21, interface friction 5, true false positive 3.
False-positive rate: 3 / 29 = **10%** without friction, 8 / 29 = **28%** with friction.
`docs/09` reported 59% (46% adjusted) for the old checker: the drop comes mostly from checker
changes (locks, `slices` and sort helpers are no longer reported), not from sinks. The sinks
change what the 21 correct flags *lead to*: in `docs/09` 15 of them had "no safe way to write it"; now
each has one, and draft2 has 1 correct flag left.

## The nine `trial/misses` packages on the current checker

Command, one per package: `phicheck ./trial/misses/<name>`; output in appendix C.

| Package | Exit | Caught now? | Note |
| --- | --- | --- | --- |
| `genericcache` | 1 | Caught (PHI001 `map[string]T` to `log.Println`) | generics fix |
| `genericerase` | 1 | Caught (PHI002 `[]T` to `any`) | generics fix |
| `generichelper` | 1 | Caught (PHI001 `[]T` to `log.Printf`) | generics fix |
| `clinicianstdout` | 0 | **Not caught** by the checker. At run time it no longer leaks: `sinklib.Clinician` was moved off stdout, so the proof test now asserts the phone number does **not** appear (`TestClinicianStdoutNoLongerLeaks`). It would leak again if a service registered a stdout `ClinicianUI`, and the restriction on `SetClinicianUI` is documented as not enforced |
| `driverecho` | 0 | Not caught. The package uses `trial/adapted/repo`, which scans plain strings and a driver error is logged. draft2's `sinklib.DB` rebuilds the error, tested in `TestDraft2EndToEnd` (duplicate save), but nothing forces an app to use it |
| `parseerror` | 0 | Not caught. The package calls `ingest/trial.Decode`, whose error quotes the date. `ingest/trial2` avoids it by convention (static errors), nothing checks |
| `rawbody` | 0 | Not caught (`[]byte` body logged) |
| `rawrecord` | 0 | Not caught (plain-string DTO logged) |
| `sqlscan` | 0 | Not caught (plain `Scan` outside `ingest/`) |

Measured: 3 of 9 caught (exit 1 with a diagnostic), 6 of 9 exit 0 (not caught). One of the six,
`clinicianstdout`, is no longer a run-time leak in the current `sinklib`. The other five still
reproduce in `TestMisses` (`rawrecord`, `rawbody`, `parseerror`, `sqlscan`, `driverecho`: the value
appears in the captured output and the checker is silent). The three generic cases are now reported by the checker, but the code still runs and still leaks, and
`TestMisses` still asserts that for them (a checker report does not remove the leak). `TestMisses`
therefore passes for 8 packages (value escapes) and `clinicianstdout` is asserted separately as no longer leaking.

## Run-time evidence

`go test ./trial/...`: ok. New tests in `trial/proof/draft2_test.go`:

- `TestDraft2EndToEnd`: draft2 over `sinklib.DB` and the fake driver: create, JSON, HTML, a duplicate
  save (the driver echoes the row), a bad birth date, malformed JSON, the reminder job. No secret on
  stdout or in error responses; birth date and phone are absent from JSON/HTML; name, MRN and diagnosis
  are present.
- `TestFHIRDoesNotFitTrialService`: described above.
- `TestClinicianStdoutNoLongerLeaks`.

## Honest limits

- The service was written by the evaluator, who also chose which idioms to keep. The counts are
  not estimates for any other codebase, and a rate from 9 or 29 diagnostics has no useful precision.
- The classification is mine. Three calls are arguable: #1, #2 and #6 (false positive versus "erasure
  into `any` is a design reason") and #5 (correct versus false positive). Moving all four to
  correct flag gives 0 / 9 false positives; moving #5 the other way gives 4 / 9 (44%) without friction.
- The remaining diagnostics were left as they are on purpose. Avoiding them would mean
  redesigning the service around the checker (a concrete repository type, no cache in the server),
  which is a result about design cost, not about the checker, and was not tried.
- The service hands PHI across many module-local interfaces. A service that used concrete types
  would show a lower count and a different shape of friction.
- `ingest/trial2` is a hand-written decoder with policies chosen by me. `ingest/fhir` is safer but
  did not fit; this is a finding about that adapter's schema and policy table, not a fix.
- No real database, driver or listening server; `net/http/httptest` and a fake driver only.
- Adding `ingest/trial` and `ingest/trial2` (both import `trial/patient`) makes `go test ./cmd/phicheck`
  fail four tests (`TestAdoptedModule`, `TestVetTool`, `TestPathFlags`, `TestFailClosed`), because those
  tests copy all of `ingest/` into a temporary module where `trial/patient` does not exist. With both
  directories moved aside the package passes. This is a property of keeping trial code under `ingest/`
  (the checker only lets `ingest/` mint values); I did not edit those tests.
- `trial/proof` itself is reported by the checker (3 diagnostics, as in `docs/09`).

## Appendix A: `phicheck ./trial/draft/...` before the rewrite (exit 1, 29 diagnostics)

```
trial/draft/api/api.go:35:29: PHI001 *api.Server (contains phi.Sensitive) passed to untrusted (*net/http.ServeMux).Handle. PHI may only leave via sinklib
trial/draft/api/api.go:48:76: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted context.WithValue. PHI may only leave via sinklib
trial/draft/api/api.go:60:37: PHI001 patient.Patient (contains phi.Sensitive) passed to interface method Save: callee unknown at compile time, so flow cannot be verified
trial/draft/api/api.go:64:72: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*log/slog.Logger).Info. PHI may only leave via sinklib
trial/draft/api/api.go:67:28: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*encoding/json.Encoder).Encode. PHI may only leave via sinklib
trial/draft/api/api.go:81:38: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*encoding/json.Encoder).Encode. PHI may only leave via sinklib
trial/draft/api/api.go:82:41: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted fmt.Errorf. PHI may only leave via sinklib
trial/draft/api/api.go:92:28: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*html/template.Template).Execute. PHI may only leave via sinklib
trial/draft/api/api.go:96:34: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted fmt.Fprintf. PHI may only leave via sinklib
trial/draft/dbsink/dbsink.go:15:39: PHI003 phi.Concretize lets PHI leave its policy container; only trusted packages (sinklib) may call it. Use a sinklib sink instead
trial/draft/jobs/reminders.go:70:31: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted log.Printf. PHI may only leave via sinklib
trial/draft/jobs/reminders.go:71:35: PHI001 patient.Patient (contains phi.Sensitive) passed to interface method Remind: callee unknown at compile time, so flow cannot be verified
trial/draft/jobs/reminders.go:72:25: PHI002 append converts *jobs.ReminderError (contains phi.Sensitive) to error, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft/jobs/reminders.go:75:23: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*sync.Map).Store. PHI may only leave via sinklib
trial/draft/patientd/main.go:29:27: PHI002 composite literal converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft/patientd/main.go:30:31: PHI002 composite literal converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft/repo/repo.go:33:17: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.DB).ExecContext. PHI may only leave via sinklib
trial/draft/repo/repo.go:33:24: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.DB).ExecContext. PHI may only leave via sinklib
trial/draft/repo/repo.go:33:32: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.DB).ExecContext. PHI may only leave via sinklib
trial/draft/repo/repo.go:33:45: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.DB).ExecContext. PHI may only leave via sinklib
trial/draft/repo/repo.go:33:54: PHI001 phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.DB).ExecContext. PHI may only leave via sinklib
trial/draft/repo/repo.go:35:45: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted fmt.Errorf. PHI may only leave via sinklib
trial/draft/repo/repo.go:44:17: PHI001 *phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.Row).Scan. PHI may only leave via sinklib
trial/draft/repo/repo.go:44:25: PHI001 *phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.Row).Scan. PHI may only leave via sinklib
trial/draft/repo/repo.go:44:34: PHI001 *phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.Row).Scan. PHI may only leave via sinklib
trial/draft/repo/repo.go:44:48: PHI001 *phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.Row).Scan. PHI may only leave via sinklib
trial/draft/repo/repo.go:44:58: PHI001 *phi.Sensitive[string] (contains phi.Sensitive) passed to untrusted (*database/sql.Row).Scan. PHI may only leave via sinklib
trial/draft/repo/repo.go:79:20: PHI002 variable declaration converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft/repo/repo.go:87:33: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted log/slog.Debug. PHI may only leave via sinklib
```

## Appendix B: `phicheck ./trial/draft2/... ./ingest/trial2` (exit 1, 9 diagnostics)

```
trial/draft2/api/api.go:28:29: PHI001 *api.Server (contains phi.Sensitive) passed to untrusted (*net/http.ServeMux).Handle. PHI may only leave via sinklib
trial/draft2/api/api.go:41:76: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted context.WithValue. PHI may only leave via sinklib
trial/draft2/api/api.go:65:37: PHI001 patient.Patient (contains phi.Sensitive) passed to interface method Save: callee unknown at compile time, so flow cannot be verified
trial/draft2/jobs/reminders.go:70:35: PHI001 patient.Patient (contains phi.Sensitive) passed to interface method Remind: callee unknown at compile time, so flow cannot be verified
trial/draft2/jobs/reminders.go:71:25: PHI002 append converts *jobs.ReminderError (contains phi.Sensitive) to error, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft2/jobs/reminders.go:74:23: PHI001 patient.Patient (contains phi.Sensitive) passed to untrusted (*sync.Map).Store. PHI may only leave via sinklib
trial/draft2/patientd/main.go:27:27: PHI002 composite literal converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft2/patientd/main.go:28:31: PHI002 composite literal converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
trial/draft2/repo/repo.go:97:20: PHI002 variable declaration converts *repo.Memory (contains phi.Sensitive) to repo.Repository, erasing the PHI type so no later check can see it. Keep the concrete type
```

## Appendix C: `phicheck ./trial/misses/<name>` for each package

```
=== trial/misses/clinicianstdout
exit 0
=== trial/misses/driverecho
exit 0
=== trial/misses/genericcache
trial/misses/genericcache/x.go:14:51: PHI001 map[string]T (type parameter, may carry PHI) passed to untrusted log.Println. Keep PHI-typed values out of generic code that prints
exit 1
=== trial/misses/genericerase
trial/misses/genericerase/x.go:14:62: PHI002 composite literal converts []T to any: its type parameter may carry PHI, and no later check can see it. Keep the concrete type
exit 1
=== trial/misses/generichelper
trial/misses/generichelper/x.go:13:60: PHI001 []T (type parameter, may carry PHI) passed to untrusted log.Printf. Keep PHI-typed values out of generic code that prints
exit 1
=== trial/misses/parseerror
exit 0
=== trial/misses/rawbody
exit 0
=== trial/misses/rawrecord
exit 0
=== trial/misses/sqlscan
exit 0
```
