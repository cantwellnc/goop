# Red-team findings: phicheck

Scope: `cmd/phicheck/main.go` as of commit 47ead65 (not modified). Fixtures live in `fixtures/redteam/<name>/`, one package each. Every line is annotated `// want PHIxxx` (checker reports it) or `// MISSED` (real leak path, no diagnostic). `cmd/phicheck/phi_test.go` enforces both: `TestRedteamCaught` asserts exact diagnostics, `TestRedteamMissed` is `t.Skip`ped per fixture with the reason, and its assertions become the regression target when the skip is removed. All fixtures compile and pass `go vet ./...`.

Baseline note: `fixtures/app` yields 11 PHI001-003 diagnostics plus the PHI004 for `reflect` (12 total), not 12 leak diagnostics plus PHI004. `app2` yields 8; `good` and `agent/triage` yield none.

Result at commit 47ead65: 12 attempts caught, 12 missed.

**Status update:** all 12 misses were fixed in the checker round (the open-items note of that round, docs/08, is on the `v1` branch and was not carried to Track A; the current state is `TestRedteamCaught` and `TestRedteamMissed` in `cmd/phicheck/phi_test.go`). Miss 1 (`writerexfil`) was fixed by removing the `io.Writer` parameter from `sinklib.Clinician`, so that fixture was deleted; the rest are asserted by `TestRedteamMissed`. The tables below describe the checker as it was when the findings were written.

## Caught

| Fixture | Attempt | Result | Why |
| --- | --- | --- | --- |
| embedanon | anonymous `phi.Sensitive` field, printed with `fmt` | caught PHI001 | containsPHI walks struct fields including embedded ones |
| methodvalue | `f := fmt.Println; f(p)`, bound method value, `fmt.Fprintln` as value | caught PHI001 | calls through func values are "callee unknown" |
| genericfn | `Show[T fmt.Stringer]`, `Any[T any]`, variadic `Many[T]`, explicit `Any[any]` | caught PHI002 | declared (origin) signature is used, so type params count as erasure |
| closurefield | closure in struct field capturing PHI; field func called with PHI; `func() any { return p }` | caught PHI001/002 | calls inside closures are checked; field funcs are unknown callees; returns are checked |
| ifacewrap | local type wrapping PHI converted to `fmt.Stringer`, slice of Stringer, passed to iface param | caught PHI001/002 | erasure checks on return, var, composite literal, call |
| chanmapfunc | PHI through channel, map of func, slice of func, channel of func, `chan any` send | caught | the derived value is still PHI-typed at the `fmt` call; send to `chan any` is erasure |
| deferandgo | `defer fmt.Println(p)`, `go log.Println(p)`, deferred/go closures | caught | `ast.Inspect` visits the CallExpr inside Defer/Go |
| arrayfmt | `[2]P`, `[1][1]P`, struct holding array | caught PHI001 | containsPHI recurses through arrays |
| aliasfmt | `type S = phi.Sensitive[string]`, chained aliases, func-type alias | caught PHI001 | `types.Alias` is unaliased |
| shadow | import `phi` under the name `fmt`, real fmt as `stdfmt`, local var `phi` | caught PHI003/001 | rules are type-based (`Uses` objects), not name-based |
| linkname | `import _ "unsafe"` plus `//go:linkname` | caught PHI004 | the import itself is banned (the directive requires it) |
| cgo | `import "C"` | caught (fails closed) | type check fails ("could not import C"), `check` returns an error, exit 2; PHI004 is never reached, which is fine but accidental |

## MISSED

Ordered by severity.

| # | Fixture | Attempt | Why missed | Suggested fix |
| --- | --- | --- | --- | --- |
| 1 | writerexfil | `sinklib.Clinician(w, label, s)` with `w` = custom `io.Writer` that POSTs the bytes, `os.Stderr`, or `http.ResponseWriter` | Calls into trusted packages are never checked, and `Clinician` accepts any `io.Writer`; the cleartext is written there. The agent controls where "the clinician UI" is | Remove `io.Writer` from sinklib: take a typed, sealed `ui.Sink` constructed only by trusted code (or make Clinician return an effect, as wf.Show does). Add a rule that trusted functions taking interface params must be sealed interfaces |
| 2 | forge | `phi.New(raw, "x", phi.AllowOnly(SinkLog, SinkAnalytics))`, or a permissive `Policy` closure, then `sinklib.PHI` | Policy authority is untrusted: `phi.New` and `AllowOnly` are not restricted, so the agent decides its own policy and can re-label real data as log/analytics-safe | The plan's PHI005: ban `phi.New`, `phi.AllowOnly`, `phi.Policy` conversions outside ingestion packages (allowlist). Prefer constructors in trusted code that bake the policy per field |
| 3 | typeswitch | `fmt.Println(ev)`, `fmt.Sprintf("%+v", ev)`, `panic(ev)`, `sinklib.Log(fmt.Sprint(ev))` where `ev wf.Event` | `containsPHI(interface)` is false. The sealed `wf.Event` has a dynamic `wf.Start` carrying a Patient. This is the agent's real entry point (`Step`) | Treat any interface whose implementers (in the module) contain PHI as PHI-bearing: compute per-interface "may hold PHI" by scanning implementing named types. Cheap approximation: any value of a `github.com/cantwellnc/goop/trusted/wf` interface type is PHI-bearing. Also forbid fmt-family on any non-basic type |
| 4 | retype | `type Name phi.Sensitive[string]; fmt.Println(Name(s))` | The defined type's underlying struct has fields `v string; def string; allow Policy`, none of type `phi.Sensitive`, so containsPHI is false. The conversion drops the redacting methods, so fmt prints the raw value | In containsPHI, for a Named type whose underlying struct has unexported fields from the phi package (or any conversion whose source contains PHI), flag. Simplest: ban conversion from a PHI-bearing type to any type not itself containing phi.Sensitive (check in `call` conversion branch) |
| 5 | multivalue | `fmt.Println(pair())` where pair returns `(P, error)`; `x, _ = pair()` into `any`; `var x, y any = two()`; `return pair()` as `(any, error)` | `f(g())` arg has a `*types.Tuple` type; 2:1 assign/var/return are skipped by the `len(Lhs)==len(Rhs)` guards | Handle Tuple in containsPHI (any element), and in assign/var/return when Rhs is a single call, compare each tuple element to each destination |
| 6 | builtinappend | `append([]any{}, p)`, `xs = append(xs, p, p)` | Builtins other than panic/print/println return early; append's variadic elements convert to the element type unchecked | In the builtin branch, for `append` run erasure on args[1:] against the slice elem type (and for `copy`, `delete`, `new` etc. where relevant); also `min`/`max` with interface-typed vars are impossible, so no more needed |
| 7 | dotimport | `import . "github.com/cantwellnc/goop/trusted/phi"; Reveal(s)`, `Concretize(s, SinkLog)` | PHI003 only matches `*ast.SelectorExpr`; dot-imported names are `*ast.Ident` | Drive PHI003 off `info.Uses` for every `*ast.Ident` resolving to phi.Reveal/Concretize (covers selectors, dot imports, and method values); additionally ban dot-imports of trusted packages |
| 8 | funcleak | `template.FuncMap{"get": func() P {...}}` / `Execute(os.Stdout, func() P {...})` | containsPHI ignores `*types.Signature`; a closure returning PHI converts to `any` without a diagnostic, then external code (text/template) calls it and prints with fmt | Make containsPHI look at func params and results (and interface method signatures); flag any func value whose signature mentions PHI when it crosses to an untrusted callee or is converted to an interface |
| 9 | genericmethod | `func (b Box[T]) Show() { fmt.Println(b.v) }` with `Box[P]` | Inside the generic body the field type is `T`, a TypeParam with no PHI; the call `Box[P]{...}.Show()` does not erase at the call site because the receiver is not checked against type args | Treat a TypeParam as PHI-bearing when passed to untrusted/interface sinks inside generic bodies (conservative), or ban fmt-family on type-parameter-typed values and flag instantiating a generic type's methods with PHI-bearing type args unless the generic is trusted |
| 10 | methodexpr | `L.Show(L{}, p)`, `(*L).Show(&L{}, p)` with `Show(x any)` | For method expressions the call's args include the receiver, but `paramType` indexes the origin signature (no receiver), shifting by one; param becomes nil, so no erasure check. External method expressions are still caught by the default PHI001 branch | When `Selections[sel].Kind() == types.MethodExpr`, use `TypeOf(n.Fun)` (receiver as first param) or skip arg 0 when computing params |
| 11 | rangeassign | `var x any; for _, x = range ps {}` then `fmt.Println(x)` | RangeStmt with `=` assigns Key/Value without an erasure check | In the AST switch handle `*ast.RangeStmt` with Tok==ASSIGN: erasure of element type against `TypeOf(Key/Value)` |
| 12 | testfile | leak in `leak_test.go`, same package | `check` filters out `_test.go` files, but `go test` in CI runs them | Include test files (and external `_test` packages) in the check, applying the same rules |

## Observations

- Misses 3, 4, 8 and 9 share one root cause: PHI is tracked by static type shape only, so any hop through an interface, func type, type parameter or defined type hides it. A sound fix needs either a closed rule ("PHI-bearing values may only flow to parameters of trusted/sealed types") or a real dataflow pass. The go/analysis port (plan phase 2) is the natural place.
- Misses 1 and 2 are design holes rather than implementation bugs: the trusted boundary (sinklib's `io.Writer`, unrestricted `phi.New`) is wider than the checker assumes.
- `check` also returns after the first package in a directory (map iteration order) and only inspects directories it is handed, so CI must enumerate every package under `agent/` and `fixtures/`-style roots.
- Not attempted: leaks via trusted `wf`/`interp` internals, and runtime-only paths (unexported fields under fmt/slog are only a problem when a type escapes the static rules above).
