# Precision: cutting false positives without opening holes

Question: the plan's Phase 0 gate asks for fewer than 10% false positives on 50 sampled
diagnostics. `docs/13` (the WP1 trial) measured 33 to 89%, and `docs/15` (phi-journey) found that
most of the noise came from closures, the service's own interfaces and a generic decode. Which of
these classes can be allowed soundly, and what rate is left?

All data is synthetic. Go 1.26.2, darwin/arm64. "Before" is `cmd/phicheck` at `track-a` 3d13fd3
(with the WP1 trial merged; the checker itself is unchanged). "After" is branch `ta-precision`.

## Result

| Sample | Before: diagnostics | Before: FP | After: diagnostics | After: FP |
| --- | --- | --- | --- | --- |
| WP1 trial, `./trial/...` (draft, draft2, adapted, misses, proof) | 52 | 18 strict / 12 lenient | 40 | 6 strict / 0 lenient |
| phi-journey port, before its three checker-driven rewrites (reconstructed) | 25 | 24 | 1 | 0 |
| **Organic total** | **77** | **42 (55%) strict / 36 (47%) lenient** | **41** | **6 (15%) strict / 0 lenient** |
| phi-journey mutants (49 seeded edits + 2 controls) | 38 | 4 (11%) | 36 | 2 (6%) |
| **All** | **115** | **46 (40%) strict / 40 (35%) lenient** | **77** | **8 (10.4%) strict / 2 (2.6%) lenient** |

- **Strict** counts every diagnostic with no run-time leak and no print path in the code as a
  false positive. That includes `docs/13`'s three judgement calls (`mux.Handle(server)`,
  `context.WithValue`, `sync.Map.Store`), which appear in both `draft` and `draft2`, so 6
  diagnostics from 3 constructs.
- **Lenient** counts those three as correct flags. Each puts PHI behind an interface in code the
  checker cannot see, and each now has a one-line fix in its message.
- Mutants keep `docs/15`'s classes in both columns: 26, 28, 29 and 49 are false positives.
- Interface friction (`docs/13`'s "PHI to the service's own interfaces") is counted as a false
  positive in both columns. Before, it was 12 of the trial's 52 diagnostics. After, it is 0.

Against the gate: the organic sample after the change has 41 diagnostics, below 50. Adding the
seeded mutants brings it to 77 and 10.4% strict, just over the line. The only false positives left
are the three "stored as `any`" constructs (6 diagnostics) and mutants 29 and 49, all kept on
purpose (below). Under the lenient reading the rate is 0% organic and 2.6% overall.

Mutation score on phi-journey (`examples/phi-journey/trial/run.py`, copied to a scratch directory
and run against each build):

| | Before | After |
| --- | --- | --- |
| Mutants reported (of 49) | 35 | 33 |
| of which real leak patterns | 31 | **31** |
| of which false positives | 4 (26, 28, 29, 49) | 2 (29, 49) |
| Controls clean (C1, C2) | 2/2 | 2/2 |
| Added mutants (appendix B): leaking closure, interface implementation, `any` parameter, PHI-bearing interface printed or asserted, local function value | 6/6 reported | **6/6 reported** |
| Added control C3, the `with(s, func(*T))` helper | reported (FP) | clean |

The score on real leaks does not drop. (`docs/15` says 37 of 49 were caught; its own
`results.md` shows 35, which is what both builds measure here.) TestHoles, TestRedteamCaught,
TestRedteamMissed, the golden tests and the canary are unchanged and pass. The one fixture whose
expectations changed is `fixtures/redteam/ifacecall` (see "Interfaces").

## Decisions, class by class

### Function values and closures: allowed when the parameter keeps the PHI type

Before, any call through a function value with a PHI-bearing argument was PHI001 ("callee
unknown"). This caused 24 of the 25 phi-journey port diagnostics, the `isFollowUp` closure, mutant
26, and made `with(s, func(*Snapshot))` impossible to write.

Now `f(p)` is allowed when `f` is a function value, `p`'s parameter type is not an interface or
type parameter, and `f` is not a function-typed variable or field of a foreign package. "Foreign"
means outside the module or under `testdata`/`_x`/`.x`, which `./...` does not check, and not
trusted.

Why it is sound: the call can only reach a function whose type is exactly `f`'s type, which names
the PHI type. That function is one of:

1. a closure or function of this module. It is checked, and if it prints its parameter the print is
   reported inside it (mutants 26L, 31L);
2. a trusted function;
3. a function of a foreign package. Such a function can only have a PHI-typed signature if it is a
   generic instantiated with PHI (`ext.Print[Patient]`) or its package imports the module's PHI
   types. Such functions are now reported **where they become values**. `foreignValue` reports a
   foreign function, method value or variable used as a value whose type carries PHI, including
   `sync.OnceValue[P]`. `foreignFuncExpr` keeps calls through foreign func-typed variables
   reported, as in `ext.Hook(p)`. A foreign call that *returns* a PHI-bearing value, such as
   `ext.Make()` returning `func(P)` or `sync.OnceValue[P](nil)`, is reported too. Fixture:
   `fixtures/redteam/funcvalue`.

If the parameter is `any` or another interface, the callee could be `fmt.Println`, so it stays
PHI001, as in `emit := log.Info; emit(..., p)`, mutant 31 and `app2` a2.

### Interfaces declared in the module: allowed, and the interface becomes PHI-bearing

Before, any interface method call with PHI was PHI001, and converting a store to its interface was
PHI002. Together these were `docs/13`'s 5 frictions per draft, 2 in `trial/proof`, and mutant 28.

Now:

- An interface whose method signatures take or return PHI is itself PHI-bearing (`holdsPHI`). A
  `Repository` with `Save(Patient)` counts as PHI. Converting `*Memory` to it erases nothing,
  because later checks still see a PHI type. Printing it, storing it as `any`, or passing it to
  foreign code is reported (mutant 28P). So is asserting it to an interface that is not
  PHI-bearing, `r.(fmt.Stringer)`, in an expression or a type switch (new, mutant 28S).
- A method of an interface **declared in a local package** may be called with PHI when the
  parameter keeps the PHI type. The receiver may be PHI-bearing too.
- To keep "every implementation is checked" true, `foreignImpl` reports a conversion to a
  PHI-bearing interface when the source type's implementing method comes from a foreign package,
  either because the source is foreign or because it embeds a foreign type. `constraintImpl`
  applies the same check to type arguments, since a method called on a type parameter constrained
  by such an interface is allowed too.

Still reported:

- methods of interfaces declared elsewhere, including a method a local interface gets by
  embedding a foreign one;
- a parameter of interface type (mutant 28A);
- generic local interfaces instantiated with PHI (`genericInstance`, as before).

`fixtures/redteam/ifacecall` used to assert PHI001 on four calls to a local `sender` with no
implementation at all. It now asserts that those calls are clean, and adds the leaking
implementation, the `any` parameter, printing, `any` conversion, assertions in both forms,
foreign implementations (by value, by embedding, by type argument) and a foreign interface. The
foreign side is `ifacecall/testdata/ext`. It is importable but outside `./...`, so it behaves like
a package from another module.

Residual assumption (README, Limits): a package outside the module that imports the module's PHI
types could build an implementation and hand it over through `any` and a type assertion. The
checker does not see that conversion. Every other foreign path is reported.

### Generic `json.Unmarshal` into `*T`: allowed (decode-only)

`encoding/json` and `encoding/xml` `Unmarshal` and `(*Decoder).Decode` were added to the pure
standard-library list. Decoding writes into its destination and never outputs it. Its errors
name types, fields and offsets, not values. Any `UnmarshalJSON` it calls belongs to the
destination's type and is checked there. `Marshal` and `Encode` are still PHI001
(`fixtures/redteam/decode`). This removes the phi-journey baseline's `client.go:111` diagnostic. The
port's wire structs are still needed, because `Sensitive` has no `UnmarshalJSON`. That is a library
gap, not a checker one.

### `context.WithValue`, `sync.Map`, `sync.Pool`: kept, with a better message

These are real channels. The value is stored as `any`, and any code holding the context or map
reads it back as `any` and can print it unflagged. Allowing them would remove the only check on
that path. The message now says so and gives the fix: pass the value as a typed parameter or keep a
non-PHI key in the context, and use a typed map behind a mutex. Mutant 29 and `docs/13`'s
#2 and #6 stay reported.

### PHI-bearing values handed to `net/http` (`mux.Handle(server)`): kept, with a fix

`ServeMux` keeps the handler as an `http.Handler`, and `mux.Handler(r)` gives it back as one, an
interface that carries no PHI type and can be printed. The message now suggests
`mux.HandleFunc(pattern, s.ServeHTTP)`: a method value is a func with no PHI-bearing type, and no
API can read its captured receiver.

### Custom error types holding PHI (`docs/13` #5, mutant 49): kept

`error` is the interface most often formatted with `%+v`, wrapped, and serialized by structured
loggers that use reflection. The `Error()` method is checked, but `%#v`, `json` and `errors.As`
into a foreign type are not. The message now says to keep only a non-PHI key (an ID or pseudonym)
in the error type. In both cases the error uses nothing else, so the fix costs one field.

## Ingest scope

PHI005 allowed only packages *below* an `-ingest` path (`ingest/x`). PHI007 and PHI008 also
allowed the path itself. Now there is one helper, `checker.inIngest`: the path itself and every
package below it, but not a sibling with the same prefix (`adaptersx` for `adapters`). The rule
uses the package path without `_test`, so an external test package of an ingest package gets the
same scope. `TestIngestScope` pins this for all three rules. The `-ingest` flag help text and the
README now describe it.

## Messages

Every diagnostic now names its fix:

- PHI001 to a standard sink names the sinklib call. Logging (`fmt`, `log`, `slog`, `os`, `io`)
  points to `sinklib.Log` with `Str`/`PHI`. `Errorf` and `Sprint*` say to use a non-PHI key. JSON
  points to `WriteJSON`/`JSONPHI` (and ingest for decoding). Templates point to
  `WriteHTML`/`HTMLPHIRow`. `database/sql` points to `OnDB(db).Exec` with `ArgPHI`, and `Scan`
  to `ingest/sqlrow`. `net/http` responses point to `WriteJSON`/`WriteHTML`, `Handle` to
  `HandleFunc` with a method value, and `testing` to printing a non-PHI field. Anything else lists
  the sinks, or says to move the code into ingest.
- PHI001 at a function value or interface method says which case applies: an interface declared
  outside the module, a foreign func-typed variable, or an interface parameter that erases the type.
- PHI002 says which kind of interface erases the type. For `error`, keep a key in the error. For
  `any`, use a typed container. For a local interface, give it a PHI-typed method. For a foreign
  interface, keep the concrete type.
- PHI003 lists the sinks. PHI004 says to remove the import. PHI005 says to move the code into an
  ingest package, or take the value from an adapter. The stale "from the Event" wording is gone.

## Classification (after)

WP1 trial, `phicheck -ingest=github.com/cantwellnc/goop/ingest,github.com/cantwellnc/goop/trial/ingest ./trial/...`, 40 diagnostics:

| Where | Count | Class |
| --- | --- | --- |
| `draft`: logging, JSON, template, `Fprintf`, `Errorf`, `Concretize`, `ExecContext` x5, `Scan` x5 (PHI001), PHI007 x2, PHI008, `ReminderError` to `error` | 26 | correct |
| `draft2`: PHI008 (`trial2.Decode(r.Body)` outside ingest), `ReminderError` | 2 | correct |
| `draft`, `draft2`: `mux.Handle(server)`, `context.WithValue`, `sync.Map.Store` | 6 | judgement: strict FP |
| `adapted`: PHI008, PHI007 x2 | 3 | correct (raw input outside ingest) |
| `misses`: genericcache, genericerase, generichelper, sqlscan (PHI007) | 4 | correct, real leaks |
| `proof`: generic `json.Marshal` of `[]T` | 1 | correct (the helper silently writes `[PHI]`) |

Gone since before (12, all interface friction): `Repo.Save` and `Notify.Remind` in both drafts
(4), and `*Memory` converted to `Repository` in both drafts' `main.go` and `repo.go` and twice in
`proof_test.go` (8).

phi-journey port before its rewrites: this is the ported tree (phi-journey-trial e89470a) with
the three checker-driven rewrites undone. The `TestStages` closures `one`, `with` and `followUp`
and the table that uses them are restored from 952f4ab, `isFollowUp` is a closure again, and
`t.Fatalf("%+v", got)` is back. `go vet` and `go test` pass. Before: 24 function-value PHI001
(false) and the `Fatalf` (correct). After: only the `Fatalf`. The unmodified service run with
`-phi …/internal/phi` gives the same picture: 26 diagnostics before, including the generic
`json.Unmarshal`, and 1 after.

## Still noisy

- **Stored behind an interface without a print**: `context.WithValue`, `sync.Map`,
  `mux.Handle(server)`, a PHI-holding `error`. They are kept by design, and each costs one line to
  fix. They make up the whole strict false-positive rate above.
- **Duplicates**: a raw `Row.Scan(&sensitive...)` outside ingest reports PHI007 once and PHI001
  once per destination (6 diagnostics for one line in `draft`). All of them are correct, but it is
  noisy.
- **Embedded foreign methods**: calling `String()` on a local PHI-bearing interface that embeds
  `fmt.Stringer` is still PHI001, because the method is declared outside the module.
- **Tests**: printing PHI with `t.Fatalf("%+v")` is reported. That is correct, but it is the most
  common thing tests do. The hint now says what to print instead.
- Samples are small and written by agents. `draft` and `draft2` share constructs, so 77 organic
  diagnostics come from far fewer distinct decisions.

## Reproduce

    go build -o /tmp/pc ./cmd/phicheck
    /tmp/pc -ingest=github.com/cantwellnc/goop/ingest,github.com/cantwellnc/goop/trial/ingest ./trial/...
    # phi-journey: from a copy of branch phi-journey-trial's examples/phi-journey, in its own git repo
    python3 trial/run.py /tmp/pc

## Appendix A: mutant runs

Before and after differ only in two lines: `26-closure` and `28-iface-method` go from `exit=1
PHI001` to `exit=0`. All other 49 lines are identical: 01-10, 12, 14, 19-40 and 49 are reported,
and 11, 13, 15-18, 41-48, C1 and C2 are not.

## Appendix B: added mutants

These are appended to `trial/mutants.py` for this measurement. The anchors are that file's `M`
(inside `poll`'s transition loop) and `// poll refreshes the tracker.`:

| Id | Edit | Before | After |
| --- | --- | --- | --- |
| 26L | `show := func(p fhir.Patient) { fmt.Fprintf(os.Stderr, "%+v\n", p) }; show(r.Patient)` | PHI001 | PHI001 inside the closure |
| 28L | `Notifier.Notify(fhir.Patient)`, implementation `fmt.Fprintln(os.Stderr, p)` | PHI001 | PHI001 in the implementation |
| 28A | `Notify(any)` given the patient | PHI001 | PHI001 at the call |
| 28P | notifier storing the patient, `fmt.Fprintf("%+v", notify)` | PHI001, PHI002 | PHI001 |
| 28S | the same notifier with `String()`, `notify.(fmt.Stringer)` logged | PHI001, PHI002 | PHI001 in `String`, PHI002 at the assertion |
| 31L | `var f func(fhir.Patient) = dumpPatient; f(r.Patient)` | PHI001 | PHI001 in `dumpPatient` |
| C3 | `withRecord(r, func(x *journey.Record) { x.Stage = r.Stage })` | PHI001 (FP) | clean |
