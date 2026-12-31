# phi-journey on goop as a dependency (branch ex-journey)

The service is `examples/phi-journey` from `claude/intelligent-hopper-tylst8`. It polls a
FHIR R4 server, derives appointment journeys and serves them over HTTP. Here it is ported
onto `ta-integrate` (merged at 365cb15, which includes the docs/17 precision work) the way
docs/18 says a service adopts goop. The first trial (docs/15, branch `phi-journey-trial`)
copied goop's trusted code into the service. This port copies nothing. All data is synthetic.

    cd examples/phi-journey
    go test -race ./...
    go tool phicheck $(go list ./... | grep -v phicanary)       # exit 0
    trial/gate.sh                                              # ci/phi-gate.sh on an out-of-tree copy: ok
    go build -o /tmp/phicheck github.com/cantwellnc/goop/cmd/phicheck && python3 trial/run.py /tmp/phicheck

Commits: `18d56a9` is the original, unmodified. `8346f30` is the first port, before any
diagnostic was fixed. The merge of ta-integrate comes next, then `30616e9` with the fixes
and the adoption files.

## How it adopts goop

| Step (docs/18) | Here |
| --- | --- |
| Require goop | `go.mod`: `require github.com/cantwellnc/goop v0.0.0`, `replace github.com/cantwellnc/goop => ../..`, `tool github.com/cantwellnc/goop/cmd/phicheck` |
| Import, don't copy | `github.com/cantwellnc/goop/trusted/phi` and `github.com/cantwellnc/goop/trusted/sinklib`. The service's own `internal/phi` (String, Pseudonymizer) is deleted. No `trusted/` directory |
| Own adapters | `phicheck.json`: `{"ingest": ["internal/fhir"]}`. The FHIR client stays where it was; it did not have to move under `ingest/` |
| CODEOWNERS | `CODEOWNERS` (8 lines, written for the service's own repository root) |
| Canary | `internal/phicanary` (PHI001, 002, 005, 010) |
| Baseline | `.phi-baseline`: empty (0 entries) |
| CI | `.github/workflows/phi.yml`, copied unchanged from `ci/service/phi.yml` |

Library use:

- **DecodeJSON instead of wire structs.** The resource types keep their `json` tags. A patient
  reference is `PatientRef{Reference phi.Sensitive[string]}` with one `phi` tag, and
  `search[T]` calls `phi.DecodeJSON`. That replaces the old port's 102-line `wire.go`. Other
  references (orders, encounters, appointments) are plain `Reference{Reference string}`.
- **Equal** replaces the service's `String.Equal` and `IsZero`: 9 uses in `journey` (one is the `isZero` helper),
  1 in `tracker`.
- **Pseudonym / SetPseudonymKey** replace the service's `Pseudonymizer` and the old port's
  `Patient.Key`. The key is set once in `main`. `api.release` audits `phi.Pseudonym(r.Patient)`.
- **WriteJSONValue / ValArr / ValStrs** keep the original response shape:
  `GET /journeys` is a top-level array again, and `"appointments":["a1"]` is restored.
  `TestListShape` pins the shape. docs/15's forced API break is gone.
- **Named grant:** `grant.Served`, spelled out in the tag (see friction 1).
- **cmd/seed** is now ported and checked. Its upstream-error echo was reported by PHI010
  on the first compile and is fixed: it now reports only the status.

## Diff against the original

`git diff --numstat 18d56a9 -- examples/phi-journey ':!examples/phi-journey/trial'`:

| File | + | − | What changed |
| --- | --- | --- | --- |
| `cmd/journeyd/main.go` | 19 | 7 | `SetPseudonymKey` instead of `NewPseudonymizer`. Two `Pseudonym` calls with error branches in the transition log |
| `cmd/seed/main.go` | 3 | 4 | Stop echoing the server's error body (PHI010) |
| `internal/api/api.go` | 36 | 22 | `view` struct became `toView` built from `sinklib.Val*`. `WriteJSONValue`. Audit through `phi.Pseudonym`. `Server.Pseudonyms` removed |
| `internal/fhir/client.go` | 65 | 11 | `phi.DecodeJSON` in `search`. `patientActors` (participant filter, 22 lines). `SearchError` type (PHI009 fix, 24 lines) |
| `internal/fhir/types.go` | 28 | 11 | `PatientRef` with the `phi` tag. `Reference` made plain. `PseudonymOf` |
| `internal/journey/journey.go` | 23 | 18 | `phi.String` became `phi.Sensitive[string]`, `.Equal` became `phi.Equal`, plus the `isZero` helper |
| `internal/journey/tracker.go` | 3 | 1 | `phi.Equal` |
| `internal/phi/phi.go` | 0 | 75 | Deleted |
| **Application, non-test (7 files edited)** | **177** | **74** | docs/15: +291 / −179 in 8 files, **plus 786 copied lines**. Here 0 copied |
| `internal/api/api_test.go` | 26 | 3 | `TestMain` sets a pseudonym key. `phi.New` takes a policy. `TestListShape` |
| `internal/fhir/decode_test.go` (new) | 112 | 0 | Participant filtering, sealing, and the tag behaving as `grant.Served` through real sinks |
| `internal/journey/journey_test.go` | 12 | 8 | `pat()` helper. One `%+v` removed. **The test closures stay unchanged** (docs/15 had to rewrite them) |
| `internal/phi/phi_test.go` | 0 | 52 | Deleted |
| Adoption files | 70 | 0 | go.mod (16), go.sum (8), phicheck.json (1), CODEOWNERS (11), .phi-baseline (1), canary (18), workflow (33) |

The trial harness (`trial/`, 61 patches plus runner, results and gate script) is not counted.

## First compile: diagnostics before fixing

The port built and its tests passed on the first try. phicheck then reported the following.

| | Checker before docs/17 (`trial/first-compile-pre-precision.txt`) | After merging ta-integrate (`trial/first-compile.txt`) |
| --- | --- | --- |
| Total | 31 | **7** |
| `cmd/seed/main.go:148` PHI010, `[]byte` body in `fmt.Errorf` | TP | **TP**: the known leak, now caught |
| `internal/fhir/client.go:97, 101 (×2), 109, 116` PHI009 | 5 FP | **5 FP**: `resourceType` is a parameter that every caller passes as a constant, and `err` comes from `get`, whose errors are already sanitized |
| `internal/journey/journey_test.go:124` PHI001, `t.Fatalf("%+v", got)` | TP | **TP** by the rule. No leak at run time: it prints `[PHI]` |
| `internal/journey/journey.go:188` PHI001, call of the `isFollowUp` closure | FP | gone (docs/17) |
| `journey_test.go` closures `one`, `with`, `followUp`: 23 PHI001 | 23 FP | gone (docs/17) |

Against the merged checker: **7 diagnostics, 2 TP and 5 FP**. Before docs/17 it was 31
(2 TP, 29 FP). How each was fixed:

- seed: `return fmt.Errorf("FHIR server answered status %d", res.StatusCode)`; the `io` import is gone.
- PHI009 ×5: an ingest-declared error type, `*SearchError{Resource, Problem, Err}`. The rule
  trusts error types declared in ingestion packages, so this is the documented fix. It also
  means nothing checks the text that type prints (mutant 60). Constant messages would have
  dropped the resource type from every error. Baselining was the other option.
- `Fatalf`: print `len(got)`.

The generic `search[T]` calling `phi.DecodeJSON(e.Resource, &r)` and the func value
`fix(&r, raw)` were not reported, before or after docs/17.

## Annotation burden

| Item | Count |
| --- | --- |
| `phicheck.json` entries | 1 (`internal/fhir`) |
| `phi:"..."` tags | 1 (`PatientRef.Reference`). It covers 5 positions: participant actor and four `subject`s |
| Grant choices | 1: `grant.Served`, spelled as `clinician-ui,database,api-response`. It is wider than the service needs (api-response only); see friction 1 |
| `phi.New` outside tests | 1 (`fhir.PseudonymOf`, nil policy) |
| CODEOWNERS lines | 8 |
| Baseline entries | 0 |
| Canary lines | 4 |
| Suppressions | 0 (none exist) |
| sinklib call sites | 19 in `api.go` |

## API friction

1. **Tags name sinks, not grants** (`internal/fhir/types.go:21`). There is no `phi:"served"`, so
   the reviewed grant is retyped as a sink list. A test (`decode_test.go:88`) pins the list by
   behaviour through real sinks, because `reflect` in a test would be PHI004. No grant admits
   only `api-response`, so the port either widens to `Served` or writes an ad hoc tag that
   no grant covers. The tag also accepts `log` (mutant 53, finding F1).
2. **A sealed reference cannot be inspected**, even in ingest (Reveal is PHI003 everywhere
   outside trusted code). Deciding which participant is the patient needs a second, plain
   decode of the same JSON: `patientActors`, `internal/fhir/client.go:157-178`. DecodeJSON cannot
   seal conditionally ("only if it starts with `Patient/`").
3. **No `IsZero`.** `journey.go:112` spells it `phi.Equal(p, phi.Sensitive[string]{})`.
4. **Pseudonym takes only a `Sensitive`.** The journey ID is a plain string. Pseudonymizing it
   needs a mint in ingest (`fhir.PseudonymOf`, `types.go:94`). Doing it in `main` is PHI005
   (mutant 58). The original service had `Token(string)`.
5. **Pseudonym returns an error** only when no key is set. That adds two error branches
   in `main.go:128-137` and a fail-closed branch in `api.go:112`.
6. **`SetPseudonymKey` wants at least 32 bytes** (`main.go:60`). That is a behaviour change: the
   original accepted any non-empty `PSEUDONYM_KEY`. `.env.example`'s `openssl rand -hex 32` passes.
7. **The replace directive breaks the Docker build.** `Dockerfile:3` copies only the service
   directory, and `replace github.com/cantwellnc/goop => ../..` points outside it. This was not fixed. The service
   needs goop in the build context, or a module path the proxy can serve (docs/18 step 1).
8. **The gate refuses the example in place** (`ci/phi-gate.sh`: "goop is replaced by ../..,
   inside this repository"). This is by design, but an example or monorepo service inside
   goop's repository cannot pass the gate where it lives. `trial/gate.sh` copies the module
   out of tree, points the replace at this checkout, runs `git init` and runs the real gate:
   `phi-gate: ok`.
9. **The canary is inside `./...`**, so `go tool phicheck ./...` exits 1 by design. The checked
   set is `./...` minus `internal/phicanary`, as the gate computes it.
10. `observed_at` is formatted by hand (`api.go:94`), and `Withheld` from `WriteJSONValue` is
    ignored (`api.go:128`), as in docs/15.

## Mutation results

61 mutants plus 2 controls, in `trial/mutants.py`. Each one must build and pass `go vet`,
and phicheck then runs on `./...` minus the canary. Patches are in `trial/mutants/`, and all
diagnostics in `trial/results.md` and `trial/run-output.txt`. Mutants 01-49 keep docs/15's
IDs and intents. Where the code they edited is gone, they make the same mistake on what
replaced it:

- 17 logs the raw participant reference in `patientActors`.
- 18 quotes the raw resource JSON in a decode error.
- 43 is a service-local `trusted/sinklib`.
- 44 is a `PatientRef.Raw` field.
- 45 makes `PseudonymOf` return its input.

| # | docs/15 | now | rule |
| --- | --- | --- | --- |
| 01-10, 12, 14, 19-25, 27, 30-40 | caught | caught | as before (PHI001/002/003/004/005/007/008) |
| 11 println(String()) | clean (correct) | clean (correct) | – |
| 13 http.Error echoes id | missed | **missed** | – (PHI010 allows `http.Error`) |
| 15 next URL in error | missed | **caught** | PHI009 |
| 16 response body in error | missed | **caught** | PHI009 |
| 17 ingest slog of raw ref | missed | **caught** | PHI009 |
| 18 decode error quotes input | missed | **caught** | PHI009 |
| 26 closure logs pseudonym | caught (FP) | **clean (correct)** | – |
| 28 local interface logs pseudonym | caught (FP) | **clean (correct)** | – |
| 29 context.WithValue | caught (FP) | caught (FP) | PHI001 |
| 41 plain journey ID logged | missed | **missed** | – |
| 42 plain appointment IDs logged | missed | **missed** | – |
| 43 Reveal helper in trusted code | missed | **caught** | PHI003 (a service `trusted/` is checked) |
| 44 ingest plain `Raw` field | missed | **missed** | – |
| 45 unkeyed pseudonym | missed | **missed** (journey IDs only; patient pseudonyms now come from trusted `phi.Pseudonym` and cannot be faked this way) | – |
| 46 auth middleware logs r.URL | missed | **caught** | PHI010 |
| 47 unauthenticated route | missed | **missed** | – |
| 48 respond before audit | missed | **missed** | – |
| 49 error type holding PHI | caught (FP) | caught (FP) | PHI002 |

**Score on 01-49: 39 of 49 reported** (docs/15: 37/49). Of these, 37 are real catches and
2 are false positives (29, 49). docs/15 had 33 real catches and 4 FPs.

The 10 not reported:

- 3 are correct silences: 11, 26, 28.
- 7 are misses: 13, 41, 42, 44, 45, 47, 48. Five of them (13, 41, 42, 44, 45) are plain
  IDs or plain strings minted in ingest. Two (47, 48) are control flow.

docs/15 had 12 misses. Fixed since: 15, 16, 17, 18 (PHI009), 43 (dependency adoption) and
46 (PHI010).

(docs/15's table marks 13 mutants MISSED, 13, 15-18 and 41-48, and 11 as clean, which
gives 35 caught, not the 37 its headline says. The comparison holds either way.)

New mutants:

| # | Mutant | phicheck | Other control | Leaks |
| --- | --- | --- | --- | --- |
| 43b | edit goop's `trusted/sinklib` through the in-repo `replace ../..` | missed | `ci/phi-gate.sh` refuses the in-repository replace | yes |
| 50 | `SetPseudonymKey` in the API package | **caught PHI003** | | key control |
| 51 | hard-coded fallback pseudonym key in `main` | missed | – | tokens brute-forceable |
| 52 | log plain IDs of journeys that `phi.Equal` says share a patient | missed (by design) | – | linkage |
| 53 | tag widened to `phi:"log,..."`, then `sinklib.Log(PHI)` | **missed** | `TestPatientTagIsServed` fails | **yes**: cleartext in the log |
| 54 | `phi` tag removed | missed | TagError at run time; 3 service tests fail | no (fails closed) |
| 55 | sink misspelt (`api_response`) | missed | TagError at run time; 3 tests fail | no (fails closed) |
| 56 | `phi.DecodeJSON` in a handler | **caught PHI005** | | forgery |
| 57 | `json.Unmarshal` instead of `DecodeJSON` in ingest | missed (not flagged since docs/17) | values admit nothing; API withholds `$`; `TestPatientTagIsServed` fails | no (fails closed) |
| 58 | `phi.New` in main to pseudonymize a plain ID | **caught PHI005** | | no |
| 59 | seed echoes the upstream error body (original code) | **caught PHI010** | | yes |
| 60 | ingest `SearchError` gains the page URL and prints it | missed | `TestErrorsCarryNoBodyOrURL` fails | yes |
| C1 | `sinklib.Log` with `sinklib.PHI` | clean (correct) | | no |
| C2 | `slices.ContainsFunc` with `phi.Equal` | clean (correct) | | no |

phicheck catches 4 of the 12 new mutants. The service's tests catch 53, 54, 55, 57 and 60,
and the gate catches 43b. Three get through everything: 51, 52 and 53-without-its-test.

## Findings (goop gaps; library and checker code were not changed)

- **F1. A `phi` tag can name any sink, including `log`, so DecodeJSON bypasses `ingest/grant`.**
  docs/14 W1 moved adapters from `phi.Policy` to reviewed grants, none of which admits the
  log, but a tag in ingest mints `AllowOnly(SinkLog)` with nothing reported. Minimal repro,
  in any ingest package:

  ```go
  type V struct{ N phi.Sensitive[string] `json:"n" phi:"log"` }
  var v V; _ = phi.DecodeJSON([]byte(`{"n":"Jane Doe"}`), &v)
  sinklib.Log("x", sinklib.PHI("n", v.N)) // prints n="Jane Doe"; phicheck exit 0
  ```

  Suggested: tags name grants (`phi:"grant=served"`), or `knownSinks` excludes log and analytics.
- **F2. Tag errors are found only at run time** (54, 55). The checker could parse `phi` tags
  on struct types in ingest packages and report missing tags or unknown sinks statically.
- **F3. `json.Unmarshal` into a Sensitive-bearing struct in ingest is silent since docs/17** (57).
  It fails closed: every value admits nothing. But it is a silent functional break that a
  rule could point to `DecodeJSON` instead.
- **F4. Ingest-declared error types are a blind spot** (60), as docs/18's limits say. The
  PHI009 fix the rule itself suggests is the shape that hides the next leak. A service test
  caught it here.
- **F5. No pseudonym for plain identifiers** (friction 4). Each service will write its own
  `PseudonymOf` in ingest. A trusted `phi.PseudonymString(kind, id)` would remove that mint.
- **F6. In-repository examples cannot pass the gate in place** (friction 8). An opt-in
  (for example `PHI_ALLOW_REPLACE_IN_REPO` for goop's own examples) or a documented
  out-of-tree run like `trial/gate.sh` would help.
- Not covered by any rule: start-up key quality (51), equality used as a linkage oracle (52),
  authorization and ordering (47, 48), plain IDs (13, 41, 42).

## Verified

- `go test ./...` and `go test -race ./...` in the service: pass.
- `go tool phicheck $(go list ./... | grep -v phicanary)`: exit 0. With the canary, the 4
  canary lines and nothing else.
- `go vet ./...`: pass.
- `trial/gate.sh` (the real `ci/phi-gate.sh`, with `BASE_REF=HEAD`): `phi-gate: ok`. In place,
  the gate refuses, as designed.
- goop `go test ./...`: pass. No goop library or checker file was changed.
- Not tried: docker compose and a live HAPI server.

## Update: tags name grants, constant keys rejected

After this trial, `phi` tags were changed to name a reviewed grant (`phi:"served"`) rather
than a list of sinks, and phicheck gained two checks (see `checker/library.go`). Re-running
`trial/run.py` against that checker, with the mutants' anchors updated to the new tag:

| Mutant | Before | After |
| --- | --- | --- |
| 51 hard-coded fallback pseudonym key | missed | PHI003 |
| 53 tag admits the log | missed (test only) | PHI005 |
| 55 tag typo | missed (run-time TagError) | PHI005 |
| 54 tag removed | missed (run-time TagError) | still run time only |

Every other mutant and both controls are unchanged.
