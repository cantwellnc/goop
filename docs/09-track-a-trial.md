# Track A trial: the PHI discipline on an ordinary service

> **Update after the trial.** Miss 1 (generic code) and the unreported interface-method
> calls are fixed; see `fixtures/redteam/genericslice` and `fixtures/redteam/ifacecall`. The
> parent-directory silent pass is addressed by the `go/analysis` port: use `phicheck ./...`.
> The other misses stand. The counts below describe the checker before these changes; the
> first-draft service now produces 39 diagnostics instead of 37, and the two extra ones have
> not been classified. The trial code is on the `track-a-trial` branch.

Checker under test: `cmd/phicheck` at e865546 (not modified). Go 1.26.2, darwin/arm64.
All data is synthetic.

## What was built

A patient service using only the standard library, in three stages:

| Path | What it is |
| --- | --- |
| `trial/patient`, `ingest/trial` | Domain type and FHIR-style adapter |
| `trial/draft/` | First draft: `net/http`, `database/sql` and in-memory repositories, `slog`, error wrapping, reminder job |
| `trial/adapted/` | The same service changed until `phicheck` exits 0 |
| `trial/misses/` | One package per leak that `phicheck` accepts |
| `trial/fakedb`, `trial/proof` | Small `database/sql` driver, and tests that run everything |

    go test -v ./trial/proof
    for d in trial/draft/*; do go run ./cmd/phicheck $d; done

The service was written by the person evaluating the checker. The counts depend on how it was
written and are not an estimate for other codebases.

## Headline

- The draft produced **37 diagnostics**.
- **0 were values that would have escaped at run time.** Every PHI field was already a
  `Sensitive` in an exported field, so `fmt`, `json`, `slog` and templates printed
  placeholders, and `database/sql` refused the value (`TestDraftDiagnosticsDoNotLeak`,
  `TestDraftSQLFailsAtRunTime`).
- **False-positive rate: 22 of 37 (59%).** If the five logging calls that have an easy
  rewrite count as correct rejections, it is 17 of 37 (46%).
- **9 leaks that `phicheck` accepts** were reproduced, each with the value shown escaping
  (`TestMisses`). Running the checker on a parent directory also passes silently.
- Making the draft pass meant storing, serving and passing around plain strings. In
  `trial/adapted`, `Sensitive` appears almost only at `sinklib` calls.

## Diagnostics by category

| Category | Count | Sites in `trial/draft` |
| --- | --- | --- |
| True leak | 0 | |
| False positive: nothing is output at all | 17 | `RWMutex` lock/unlock on a struct that embeds it (6); `slices.SortFunc` (2); `slices.DeleteFunc` (2); `*Memory` stored as `Repository` (3); `mux.Handle` with a server holding a cache (1); `context.WithValue` (1); `sync.Map.Store` (1); `append` of a custom error to `[]error` (1) |
| Rejected logging or error call: output would be `[PHI]`, safe rewrite exists | 5 | `slog.Info`, `slog.Debug`, `log.Printf`, `fmt.Errorf` (2) |
| Correct, but no safe way to write it | 15 | SQL bind args (5); `Scan` into `Sensitive` (5); own database sink calling `phi.Concretize` (1); JSON response (2); HTML template (1); `Fprintf` of MRN to the response (1) |

Notes on the classification:

- The three `Repository` conversions are counted as false positives because the code as written
  outputs nothing. They do guard a real hazard: `*Memory` keeps patients in an unexported field,
  where `fmt` ignores the redacting methods.
- "Nothing is output" for the 15 in the last row is also true. They are counted apart because
  the intent (persist, or show a clinician) needs a sink that does not exist.
- Tests are checked too: `trial/proof` itself gets 2 more PHI002 (the same `*Memory`
  conversion). They are not in the 37.
- In a separate probe, a generic body that does `for _, x := range v { log.Println(x) }` is
  reported even if nothing ever instantiates it with PHI. Not counted.

## Confirmed misses

Each package below gets no diagnostic. `p` is a `patient.Patient` from the adapter.

### 1. Generic code over `[]T`, `map[string]T`, `*T` (checker gap)

The worst one, because it defeats both layers: the checker does not report it, and runtime
redaction does not apply to unexported fields.

```go
type visit struct{ subject patient.Patient }

func debugAll[T any](items []T) { log.Printf("items: %+v", items) }

debugAll([]visit{{p}}) // prints {v:Synthetic Person def:[withheld] ...}
```

Also reproduced:

```go
// inferred generic constructor, then a method (trial/misses/genericcache)
type cache[T any] struct{ byID map[string]T }
func newCache[T any](m map[string]T) *cache[T] { return &cache[T]{m} }
func (c *cache[T]) dump()                      { log.Println("cache:", c.byID) }
newCache(map[string]entry{p.ID: {p}}).dump()

// type erased through a generic return (trial/misses/genericerase)
func wrap[T any](items []T) envelope { return envelope{data: items} }
log.Println(wrap([]visit{{p}}).data)
```

Cause, from reading the code: `containsPHI` has no `*types.TypeParam` case, and for a call to a
generic function in this module the check only fires when the *parameter* type is an
interface. A bare `T` parameter is caught; `[]T` is not. Explicit instantiation of a generic
*type* is caught; generic functions are not checked the same way. One possible fix is to report
untrusted generic functions instantiated with a PHI-bearing type argument; that will add false
positives on harmless generic helpers.

With exported fields the same helpers print `[PHI]`. A related effect is not a leak but is
harmful: a generic `json.Marshal` helper passes the checker and silently stores `"[PHI]"`
(`TestGenericMarshalLosesData`).

### 2. `sinklib.Clinician` writes to stdout (sink design)

```go
sinklib.Log("background job: call back due", sinklib.Str("id", p.ID))
sinklib.Clinician("phone", p.Phone) // cleartext on the same stream as the log
```

A service's stdout is normally collected as its log. From a server or a job there is no
"clinician screen" behind it.

Update: `Clinician` no longer writes to stdout (`docs/11-http-sinks.md`). `Log` writes to stdout
unless a destination is registered (`docs/14-closing-holes.md`).

### 3. Unwrapped data (limit of a type-based checker)

The README says the checker follows types, not data flow. These are the ordinary places where
that matters. The first one is created by the checker: it is what the adapted service does in
order to persist and serve patients.

| Package | Reproduction | What escapes |
| --- | --- | --- |
| `rawrecord` | `slog.Info("saving", "record", rec)` on the persistence DTO | every field |
| `rawbody` | `raw, _ := io.ReadAll(r.Body); log.Printf("received: %s", raw)` before decoding | the whole resource |
| `sqlscan` | `rows.Scan(&name, &birthDate)` outside `ingest/`, then `log.Println` | name, birth date |
| `parseerror` | `slog.Warn("rejected", "err", err)` where the adapter wraps `time.Parse` | the malformed birth date |
| `driverecho` | `slog.Error("save failed", "err", err)` where the database error quotes the row | every column |

Update (WP3, `docs/14-closing-holes.md`): `rawbody` is now PHI008 and `sqlscan` is now PHI007 outside `ingest/`, with the limits stated there.

`parseerror` is exactly what `api.create` does in both versions, which also returns the text to
the client with `http.Error(w, err.Error(), ...)`. `driverecho` depends on the driver: the fake
one here echoes the row by construction. No real driver was tested.

The adapted HTTP handlers also send the plain record as JSON and HTML to any caller, with no
policy check. That is the intended response, so it is not listed as a leak, but no tool here
looks at it.

### 4. Directory coverage (tool)

`phicheck` checks the files in one directory and does not recurse.

    go run ./cmd/phicheck trial/draft    # exit 0, although its subpackages have 37 diagnostics
    go run ./cmd/phicheck ./trial/...    # exit 2, "no such file or directory"

A CI step that names a parent directory passes without checking anything.

## A documented rule that is not enforced

PHI001 is documented to cover calls to interface methods. A direct call is not reported:

```go
type Sender interface{ Send(phi.Sensitive[string]) }

func f(s Sender, v phi.Sensitive[string]) { s.Send(v) }             // no diagnostic
func g(s Sender, v phi.Sensitive[string]) { h := s.Send; h(v) }     // PHI001
```

The likely cause: `go/types` records the type of `s.Send` without a receiver, so
`sig.Recv() != nil` is never true and the "interface method" branch in `call` does not run.
Calls to interfaces declared in the module are then treated like calls to module functions.
In the draft, `j.Notify.Remind(ctx, p)` and `s.Repo.Save(r.Context(), p)` pass.

No leak was demonstrated from this alone, because in-module implementations are checked
themselves. Fixing it will add friction: every dependency-injected repository or notifier that
takes a `Patient` will be reported.

## Hardcoded paths

- `trusted` is a fixed two-package map. `trial/draft/dbsink` cannot be made trusted, so an
  application cannot add its own sink without editing the checker.
- The adapter had to live in `ingest/trial`, away from the service, and imports the service's
  domain package.
- The package path is `github.com/cantwellnc/goop/` plus the argument as typed. An absolute path, or running from a
  subdirectory, gives false PHI005 on a correct adapter:

        go run ./cmd/phicheck $PWD/ingest/trial     # 2 false PHI005
        cd ingest && phicheck trial                 # 2 false PHI005

## What a team would need

Ranked by the number of draft diagnostics it would address.

| Rank | Need | Hits | Where |
| --- | --- | --- | --- |
| 1 | Allow operations that output nothing on values holding PHI: locks, `slices` and `sync.Map` helpers, handler registration, context values, interface storage | 17 | checker |
| 2 | Database sink that binds and scans `Sensitive` (scan must mint with a policy, so it has to be trusted) | 11 | `sinklib` / `phi` |
| 3 | Structured logging with levels, errors and non-string fields. `sinklib.PHI` takes only `Sensitive[string]` | 5 | `sinklib` |
| 4 | Response sinks for JSON and HTML to an authorized clinician. It needs a type only trusted code can construct, or it reopens the old `io.Writer` hole | 4 | `sinklib` |
| 5 | Outbound notification sink (SMS needs the real number) | 0 (the call is not reported); forced plain strings in `adapted/jobs` | `sinklib` |
| 6 | A way to declare application trusted and ingest packages | 1 | checker |

Also needed, not counted: move `Clinician` off stdout; make the adapter's errors free of input
values (a convention or a lint, since `error` is just a string).

## Not tried

- A real database or driver, or a listening server (handlers were driven with `httptest`).
- Third-party libraries: gRPC, ORMs, logging or tracing SDKs.
- Comparing, validating or deriving from a `Sensitive` (age from birth date, lookup by MRN,
  sort by name). The draft did not need it, so how often it hurts is unmeasured.
- `encoding/xml`, `gob`, build tags, CI integration, checker run time.
- Deliberately adversarial evasions. The aim was ordinary code.
- The `ingest` package root (from the code, `github.com/cantwellnc/goop/ingest` itself would not be allowed to call
  `phi.New`; not run).
- The `track-b` branch.
