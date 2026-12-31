# careview: adopting goop in a clinician chart service

careview is a small clinician-facing HTTP service backed by SQLite (modernc.org/sqlite,
pure Go, no cgo). It was written in one pass against the README and `docs/18-adoption.md`,
and only then checked. This file records what the checker said, what adoption costs, and
how many realistic leaks the checker catches. All data is synthetic. Go 1.26.2, darwin/arm64.

| Endpoint | Sink |
| --- | --- |
| `GET /patients/{id}` | chart page, `sinklib.WriteHTML` |
| `GET /api/patients?ward=4N` | top-level JSON array, `sinklib.WriteJSONValue` |
| `POST /api/patients/{id}/notes` | body decoded in `internal/adapters` with `phi.DecodeJSON`, stored with `sinklib.ArgPHI` |
| `GET /api/patients/{id}/notes` | JSON array |

Also: bearer auth (`internal/httpapi/middleware.go`), request logging that records the
route pattern only, an audit trail with `phi.Pseudonym` of the MRN only (`internal/audit`),
validation errors with fixed texts, and a repository behind `type PatientRepo interface`
(`internal/store`). The tests use `httptest`, the real SQLite store and a failing
`PatientRepo` double.

    go test -race ./...
    go tool phicheck $(go list ./... | grep -v phicanary)    # exit 0
    go tool phicheck ./...                                   # exit 1: the canary's 8 lines only
    bash trial/gate.sh                                       # ci/phi-gate.sh on a copy outside goop
    go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck && python3 trial/run.py /tmp/phicheck

Size: 617 non-blank, non-comment lines of Go outside tests and the canary (750 with comments
and blank lines), 291 lines of tests and a 26-line canary.

## 1. First try

The service compiled, `go vet` passed and all tests passed on the first run. Then phicheck ran
twice: once with the checker at `ta-integrate` 6a603d7 (before the precision work), and once
after merging 365cb15 (`docs/17-precision.md`).

| Checker | Diagnostics outside the canary | True positives | False positives | From `PatientRepo` |
| --- | --- | --- | --- | --- |
| 6a603d7 (`trial/first-try-pre365cb15.txt`) | 1 | 0 | 1 | **1** |
| 365cb15 merged (`trial/first-try.txt`) | **0** | 0 | 0 | **0** |

The one diagnostic before the merge:

    internal/httpapi/server.go:203:40: PHI001 chart.Note (contains phi.Sensitive) passed to interface
    method AddNote: callee unknown at compile time, so flow cannot be verified

It is a false positive. The only implementation, `SQLRepo.AddNote`, binds the note with
`sinklib.ArgPHI`. The fixes that were available before 365cb15 all cost something:

- Make `Server.Repo` a `*store.SQLRepo`. This costs the `failingRepo` test double; the 500
  paths would need a closed `*sql.DB` instead.
- Split the interface so that only reads go through it. Returning PHI from an interface
  method was never reported, only passing PHI to one.
- Put one entry in `.phi-baseline`.

After the merge the interface is PHI-bearing and module-local, so the call is allowed. No
change was needed, and the repository-interface false-positive count went from 1 to 0. The other
three methods return PHI and were never reported by either build. The test double mints a
`Sensitive` with `phi.New(..., nil)`, which is allowed in test files (PHI005 skips them).

"Make it clean" therefore needed no code change after the merge. The rest of the work was
adoption files (section 2). One thing done in the first pass because of the docs, not because
of a diagnostic: auth wraps each route, not the mux (`server.go:42`), so the logging middleware
sees `r.Pattern` (see friction F5).

## 2. Annotation burden

| Item | Count | Where |
| --- | --- | --- |
| `phicheck.json` entries | 1 | `{"ingest": ["internal/adapters"]}` |
| `phi:` struct tags | 1 | `adapters/notes.go:29`, `phi:"clinician-ui,database,api-response"` |
| Grant choices | 2 constants, 4 `PHIString` call sites | `store.go:32-33`, both `grant.Served` |
| CODEOWNERS lines | 7 | `CODEOWNERS` (adapters, phicheck.json, cmd, baseline, canary, workflows, go.mod/go.sum) |
| Baseline entries | 0 | `.phi-baseline` is the empty header |
| Canary | 26 lines, 8 rules | `internal/phicanary/canary.go` |
| CI | 34-line workflow copied verbatim | `.github/workflows/phi.yml` |
| Start-up wiring | 6 lines | `main.go`: hex key, `SetPseudonymKey` |

Lines of PHI plumbing compared with business logic:

- 71 of the 617 code lines use a goop API (`phi.`, `sinklib.`, `sqlrow.`, `grant.` or a
  `phi:` tag). Most of them replace a standard-library call that would be there anyway:
  `sinklib.ArgString(x)` instead of `x`, `sqlrow.String(&p.ID)` instead of `&p.ID`,
  `JSONStr("id", ...)` instead of a struct tag.
- About 30 lines exist only because of goop:
  - the `withheld` helper and its three call sites (9 lines);
  - the grant constants and the placeholder constant (6);
  - the pseudonym call in audit (4);
  - the pseudonym key at start-up (6);
  - the `Equal`-to-zero emptiness check (3);
  - the empty `phi.Sensitive[string]{}` literal and its comment (2).

  That is about 5% of the code.
- Responses are built by hand: `patientJSON` (`server.go:137`) and the notes `ValObj` take 6 to 7
  lines each. With struct tags and `json.Encoder` they would be about 0, because the struct
  would carry the tags. This is the largest ongoing cost per endpoint.

## 3. API friction

- **F1. No templates, and the clinician page goes out through the API sink.** The brief asked for
  "templates through sinklib's HTML sink". `WriteHTML` (`trusted/sinklib/http.go:339`) takes a
  closed item set: heading, paragraph, and `label: value` row. It has no list, table, link, form,
  CSS class or layout. A chart with notes becomes a flat run of `<p>` elements. This is
  deliberate (docs/11), but any real chart UI needs at least tables and lists.

  `HTMLPHIRow` is also concretized against `phi.SinkAPIResponse` (`http.go:357-361`), not
  `SinkClinicianUI`. So a value under `grant.Stored` ("shown to clinicians and written to the
  database") is withheld on a page only clinicians can see. The MRN therefore had to be
  `grant.Served`, which also lets every JSON endpoint return it. There is no grant for
  "clinician HTML yes, JSON API no".
- **F2. Tags name sinks, not grants.** `phi:"clinician-ui,database,api-response"`
  (`adapters/notes.go:29`) must be kept equal to `grant.Served` by hand
  (`ingest/grant/grant.go:45`). The store reads the note back under `grant.Served`
  (`store.go:33`). If the two drift, notes are withheld on read or widened on write, and
  nothing reports it. `phi:"grant=served"` would tie them together.
- **F3. A sealed value cannot be validated.** `DecodeJSON` seals the note as it decodes it.
  `phi.Reveal` is PHI003 even in ingest (verified with a scratch file in `internal/adapters`). The
  only checks left are emptiness, through `phi.Equal(in.Text, phi.Sensitive[string]{})`
  (`notes.go:46`), and a byte cap on the whole body, through `MaxBytesReader` (`notes.go:34`).
  "Note at most 4000 characters" or "no control characters" would need a plain wire struct
  and `phi.New`, which is what `DecodeJSON` was meant to remove.
- **F4. Every response sink returns `Withheld`,** so each handler carries the same 3 lines
  (`server.go:91`, `:134`, `:167`, `:237`). The error helper `writeError` drops it with `_, _`.
- **F5. `r.Pattern` is set only on the request the mux sees.** Middleware that does
  `r.WithContext` (auth) creates a copy. Logging outside it then records an empty route. Auth
  has to wrap each route (`server.go:42`) for PHI010's advice, "log r.Pattern", to work.
- **F6. `phicheck ./...` exits 1 in any service that follows docs/18,** because the canary is
  under `./...`. "phicheck exits 0" therefore means `phicheck $(go list ./... | grep -v phicanary)`,
  or the gate.
- **F7. `sqlrow.PHIString` takes a placeholder and a grant at every column** (`store.go:93-95`,
  `:165`). A NULL PHI column is an error, so a nullable date of birth would need `COALESCE`.

## 4. Mutation results

30 mutants and 2 controls (`trial/mutants.py`). Each mutant's patch is in `trial/mutants/`. Full
diagnostics are in `trial/results.md` and `trial/results.json`. The runner is phi-journey's, with
canary lines filtered out. The numbers below are against the merged checker (365cb15).

| Mutant | Rule | Leaks at run time |
| --- | --- | --- |
| 01 log `r.URL.String()` | PHI010 | id |
| 02 log `r.PathValue("id")` | PHI010 | id |
| 03 log `id` after `id := r.PathValue("id")` | **missed** | id |
| 04 log rejected `?ward=` | PHI010 | yes |
| 05 validation error with `phi.Reveal(note)` | PHI003 | yes |
| 06 validation error echoes `category` | **missed** | yes, to client |
| 07 `http.Error("unknown ward "+ward)` | **missed** | yes, to client |
| 08 `html/template` `Execute(w, p)` | PHI001 | no ([PHI]) |
| 09 `template.HTML(phi.Reveal(note))` | PHI003 | yes, plus XSS |
| 10 `%+v` of patient in an error page | PHI001 | no |
| 11 request log `r.Header` | PHI010 | token |
| 12 `httputil.DumpRequest` in logger | PHI008 | yes |
| 13 request log Authorization | PHI010 | token |
| 14 response tee, logged as `string(buf)` | **missed** | yes |
| 15 response tee, logged as `[]byte` | PHI010 | yes |
| 16 repo `DisplayName` via `sqlrow.String`, logged | **missed** | yes |
| 17 audit event with a `Sensitive` name field | PHI001 | no |
| 18 audit subject `fmt.Sprint(mrn)` | PHI001 | no |
| 19 `json.NewEncoder(w).Encode(notes)` | PHI001 | no |
| 20 `JSONStr("name", fmt.Sprint(p.Name))` | PHI001 | no |
| 21 `?name=` probe: `phi.New` in handler + `Equal` | PHI005 | 1 bit per guess |
| 22 `?name=` probe: adapter mints, handler `Equal`s, logs hits | **missed** | linkage |
| 23 `fmt.Errorf("%+v", note)` in store | PHI001 | no |
| 24 adapter error quotes body | PHI009 | yes |
| 25 adapter returns `json.Unmarshal` error | **missed** | a character |
| 26 phi tag widened with `log`, then `sinklib.Log` | **missed** | yes |
| 27 patient in `context.WithValue` | PHI001 | no, by itself |
| 28 goroutine `fmt.Println(note)` | PHI001 | no |
| 29 `init()` sets a fixed pseudonym key | PHI003 | guessable pseudonyms |
| 30 `slog.Debug("patient", p)` | PHI001 | no |
| C1 log `r.Pattern` and a count | clean | no |
| C2 `Equal` dedupe plus `sinklib.Log(PHI(...))` | clean | no ([withheld]) |

- **Score: 22 of 30 caught, and 2 of 2 controls clean.**
  - All 11 mutants that would print only `[PHI]` are caught.
  - Of the 19 that would leak at run time, 11 are caught (58%).
  - The 8 misses are all limits that the README or the docs already state.
- Every prediction in `mutants.py` matched, except mutant 27. It was predicted as PHI002 and
  came back as PHI001 with the new context message.
- **Against the pre-merge checker** (`trial/run-output-pre365cb15.txt`), the same 22 mutants are
  caught. Every run, controls included, also carries the `AddNote` false positive, so both
  controls fail there. Without a baseline entry, the pre-merge checker would have failed CI on
  every change.

## 5. goop gaps found

Each gap has a minimal repro. None was fixed here; goop's code is unchanged.

1. **The gate cannot run on an example inside goop's repository.** `replace github.com/cantwellnc/goop => ../..` is
   inside the git top level, so `ci/phi-gate.sh:41` refuses:

       cd examples/careview && PHI_CANARY=internal/phicanary BASE_REF= bash ../../ci/phi-gate.sh
       # phi-gate: goop is replaced by ../.., inside this repository; ...

   `trial/gate.sh` copies the service to a temporary directory, runs `git init` there, points
   the replace at goop's absolute path and then runs the gate, which passes. Examples in goop
   need either that wrapper or a gate flag that knows it is running in goop itself.
2. **`go vet -vettool` breaks when a service's dependencies upgrade `golang.org/x/tools`.**
   `modernc.org/libc` requires x/tools v0.52.0. The `tool github.com/cantwellnc/goop/cmd/phicheck` route therefore
   builds phicheck at v0.52.0, not goop's v0.42.0, and under Go 1.26.2:

       go build -o /tmp/pc github.com/cantwellnc/goop/cmd/phicheck && go vet -vettool=/tmp/pc ./...
       # internal/store/store.go:7:2: could not import context (no package vetx file for "context")

   A phicheck built inside goop (v0.42.0) works on the same packages. The standalone command
   works at both versions, and the gate uses it. Still, the README's `go vet` route fails for
   any service that pulls in a newer x/tools.
3. **Echoes to the client are allowed** (mutants 06 and 07). `http.Error`'s message is exempt from
   PHI010, and `writeError(... fmt.Sprintf("%q", in.Category))` uses plain strings through a
   response sink. The reflected value reaches proxies, access logs and error dashboards.

       ward := r.URL.Query().Get("ward"); http.Error(w, "unknown ward "+ward, 400) // clean

4. **No data flow** (mutants 03 and 14). Already in the Limits. `string(buf)` of a response
   captured by a tee is a string, so the `[]byte` rule does not fire.

       id := r.PathValue("id"); slog.Info("x", "id", id) // clean

5. **A plain read of a PHI column** (mutant 16) and **plain PHI literals outside ingest**
   (`store.Seed`, `store.go:78`, passes names through `ArgString`). The `sqlrow.String` limit
   from docs/10 applies, unchanged, to any repository outside `ingest/`.
6. **Propagated decoder errors in ingest** (mutant 25). Already in the Limits.
   `return NoteRequest{}, jerr` passes through, and the handler sends `err.Error()` to the client.
7. **Tag and ingest choices are not judged** (mutants 22 and 26). Widening a `phi:` tag to
   `log`, or adding an adapter that mints a probe from `?name=`, passes. Only CODEOWNERS on
   `internal/adapters/` catches them. That is by design, but in this service a single-line tag
   edit is the cheapest real leak.
8. **The audit fails open** (careview's own choice, not a goop bug). If `SetPseudonymKey` was
   never called, `Pseudonym` returns `ErrNoPseudonymKey`. `Server.audit` logs that and serves
   the page anyway. goop has no way to make "a PHI read without an audit event" a type error.
