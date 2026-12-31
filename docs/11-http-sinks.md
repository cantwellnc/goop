# HTTP response sinks and the clinician sink

The trial (`docs/09-track-a-trial.md`) found two gaps: JSON and HTML responses carrying PHI were
correctly flagged but the team had no safe way to write them, and `sinklib.Clinician` wrote
cleartext to stdout, which in a service is the log stream. This change adds response sinks and
moves the clinician destination out of the callers' reach. Standard library only.

## API

New sink, `trusted/phi/sink_http.go`: `phi.SinkAPIResponse`. It is separate from
`SinkClinicianUI` on purpose: what a clinician sees on a screen is not thereby fit for every API
client. A policy decides per field. `fake.Name` (clinician only) is withheld in a response;
`fake.APIName` and `fake.APIAge` (`ingest/fake/http.go`) are admitted.

`trusted/sinklib/http.go`:

```go
withheld, err := sinklib.WriteJSON(w, http.StatusOK,
    sinklib.JSONStr("ward", p.Ward),
    sinklib.JSONPHI("name", p.Name),          // Sensitive[string]
    sinklib.JSONPHIInt("age", p.Age),         // Sensitive[int64]
    sinklib.JSONObj("visit", sinklib.JSONBool("open", true)),
    sinklib.JSONArr("alerts", sinklib.JSONItem(sinklib.JSONStr("text", "x"))),
)
withheld, err = sinklib.WriteHTML(w, http.StatusOK, "Patient",
    sinklib.HTMLHeading("Summary"), sinklib.HTMLText("..."),
    sinklib.HTMLRow("Ward", p.Ward), sinklib.HTMLPHIRow("Name", p.Name), sinklib.HTMLPHIText(p.Name))
```

Both return `(Withheld, error)`. See `fixtures/httphandler` for a handler written the way an app
team would, and `fixtures/redteam/httpplain` for the plain `json.NewEncoder(w).Encode(p)` and
`template.Execute(w, p)` versions, which phicheck reports.

## Decisions

**A body is an ordered list of typed fields, not `any`.** `JSONField` has unexported members and
constructors for string, int64, bool, Sensitive string, Sensitive int64, object and array of
objects. There is no path from a struct, map or `any` into it, so no reflection and no
`MarshalJSON` hook can pick up a value the caller did not hand over as a `Sensitive`. Order is
preserved. (The top level was always an object; `docs/16-library-api.md` adds `JSONValue` and
`WriteJSONValue` for top-level arrays and scalars and for arrays of scalars.) Floats and null are not offered; add them here when
needed (with a review).

**Concretize at write time, against one fixed sink.** The field keeps the `Sensitive`. The sink
name is a constant inside sinklib, so the caller cannot ask for a different sink.

**Jeeves rule and no silent fallback.** A field whose policy does not admit `SinkAPIResponse`
sends the Sensitive's default, and the response contains nothing else about it (same key, same
shape, no marker). The developer finds out through the returned `Withheld` list: key paths such
as `visit.note` or `alerts[1].text` (HTML: the row label, or `item[n]`). It holds names only.
`Withheld.Err()` turns a non-empty list into `*WithheldError` for tests and strict handlers.
`phi.Admits(s, sink)` (new, in `sink_http.go`) is what lets the sink tell "withheld" from
"the value happens to equal its default". It leaks one bit of policy, never the value.

**Errors are static.** `ErrBadStatus`, `ErrEmptyKey`, `ErrDuplicateKey`, `ErrTooDeep`,
`ErrTooLarge` are built from no input, so they cannot contain a value or a key. A write failure is
wrapped from the network error only. On any build error nothing of the caller's data is sent: the
body is built completely first, then a fixed `{"error":"internal"}` (or a fixed page) goes out with
status 500.

**JSON** is produced with `encoding/json`'s string encoder for every key and value. It escapes
quotes, backslashes, control characters, U+2028/2029 and `< > &` (as `<`), and replaces
invalid UTF-8. Keys are escaped too (key injection test). Duplicate and empty keys are errors:
duplicate keys are parsed differently by different clients, which is an injection of its own.
Depth is capped at 16 and the body at 4 MiB.

**HTML uses `html.EscapeString`, not `html/template`, on purpose.** `html/template` is a
contextual escaper for templates that place data in attributes, URLs, scripts and styles. This
sink has none of those contexts: the page structure is generated in sinklib from a closed set of
items (heading, text, row) and every caller string lands in element text content, where one
context-free escape (`& < > " '`, after replacing invalid UTF-8 and NUL) is complete. Not
accepting a caller-supplied template removes the usual escape hatches (`template.HTML`, `FuncMap`,
templates parsed from data). A new item type that puts data in an attribute or URL needs its own
reviewed escaper. The page also carries a CSP of `default-src 'none'`, so a page with an
escaping bug would still run no script.

**Status codes.** 2xx with a body and 4xx/5xx only. 1xx, 3xx (a `Location` header is a channel
the sink cannot protect), 204 and 205 are refused.

**Headers**, set by overriding (`Set`/`Del`, so earlier middleware cannot weaken them):
`Cache-Control: no-store`, `Pragma: no-cache`, `Content-Type` with charset, `Content-Length`,
`X-Content-Type-Options: nosniff`, `X-Robots-Tag: noindex, nofollow`, `Referrer-Policy:
no-referrer`, `Cross-Origin-Resource-Policy: same-origin`, a CSP with `default-src 'none'` and
`frame-ancestors 'none'`, `X-Frame-Options: DENY`. `ETag`, `Last-Modified` and `Content-Encoding`
are removed (validators invite conditional requests and shared caching; a stale `Content-Encoding`
would mislabel the bytes). So are `CDN-Cache-Control`, `Cloudflare-CDN-Cache-Control`,
`Surrogate-Control`, `Expires` and `Age` (audit H1): CDNs honour the first three over
`Cache-Control`, so earlier middleware could otherwise get PHI cached at the edge.

**Write errors.** A failing `w.Write` returns `sinklib.ErrWrite`, not the writer's error: a
wrapping writer (compression, tracing) may quote the bytes it was given (audit H2). Context and
`net/http` sentinels survive for `errors.Is`.

**Redaction under fmt.** `JSONField` and `HTMLItem` hold Sensitive values in unexported fields,
which `fmt` would print raw (the same gap noted for `Sensitive` itself). They implement
`String`, `GoString`, `Format` and `MarshalJSON` to print a fixed placeholder, including inside
slices and maps (tested). This is defense in depth; the checker's type rule already forbids
passing them to a printing function.

## `sinklib.Clinician`: what changed and why

`Clinician(label, s)` keeps its signature, so `fixtures/good` and every existing call site compile.
It no longer touches stdout.

```go
type ClinicianUI interface{ Show(label, value string) error }
func SetClinicianUI(ui ClinicianUI) error   // one-shot: first call wins
func TryClinician(label string, s phi.Sensitive[string]) error
```

- The destination is a process-wide `ClinicianUI` that trusted startup code installs once. A
  second `SetClinicianUI` returns `ErrClinicianUIAlreadySet`, so code that runs later cannot
  redirect cleartext. There is no `io.Writer` parameter (the earlier design removed one for the
  same reason).
- The default is a no-op, not stdout. `Clinician` drops the value and prints one fixed notice to
  stderr (no label, no value) so the missing wiring is noticed. `TryClinician` returns
  `ErrNoClinicianUI` or the destination's error for callers that must not drop.
- The real implementation (a websocket to the clinician session, an internal-only channel) is trusted
  code: it receives cleartext, so it must not log or store it. Do not register stdout in a service.
  `cmd/demo` registers a stdout UI because a terminal is its "screen"; that is the only change
  there.

**This restriction is not enforced yet.** The checker's restricted table
(`checker/checker.go`, `restricted` and `restrictedUse`) only matches functions of the `phi`
package by name. I did not edit `checker/`. Until the entries below exist, the following pass
phicheck with exit 0 (verified with a scratch package): an untrusted package calling
`sinklib.SetClinicianUI` with its own `ClinicianUI`, and calling `phi.Admits`.

Needed checker change (for whoever owns `checker/`):

1. Add `"Admits": true` to `restricted` (it is a `phi` function, so the existing PHI003 path
   covers it).
2. Add a second table keyed by package and name, for functions outside `phi`, reported as PHI003
   (or a new code) wherever the caller package is not trusted and not the module's `main`
   package: `{"<module>/trusted/sinklib": {"SetClinicianUI"}}`. `restrictedUse` currently returns early
   unless `fn.Pkg().Path() == c.phi`; the new table is consulted before that check, using
   `c.module + "/trusted/sinklib"`. Allow only `package main` as caller: that is "trusted startup
   code" in the sense of the code owners, and it needs a CODEOWNERS line for `main`
   (`/cmd/<service>/main.go`) so a change there gets human review.

Until then, treat any diff that mentions `SetClinicianUI` as a review item.

## What a reviewer must check before approving a change here

This is trusted code: phicheck does not look inside `trusted/`, so nothing machine-checks it.

1. Every caller string reaches output only through `json.Marshal`'s string encoder or `esc`. Any
   new item type or output context (attribute, URL, script, style, header value) has its own
   reviewed escaper and a hostile-input test.
2. No `any`, reflection, `template.HTML`, `FuncMap` or caller-supplied template appears in the
   API. Constructors take plain types or `Sensitive[T]` only.
3. Sensitive fields are concretized only against `phi.SinkAPIResponse`, and every Sensitive
   field adds its name to `Withheld` when `phi.Admits` is false.
4. Error values stay static: no `fmt.Errorf` with a field, key, label or body in it.
5. Nothing is written before the body is complete, and the fixed fallback is used on every error.
6. Header changes only tighten. Removing a header or loosening the CSP is a security decision.
7. No new import that logs, writes files or opens sockets. `sinklib.Log` writes to the registered
   `LogDestination`, or to stdout when none is registered (`docs/14-closing-holes.md`).
8. No change makes `Clinician` write anywhere except the registered `ClinicianUI`; registration
   stays one-shot; `Admits` and `SetClinicianUI` are restricted in the checker.
9. New policies that admit `SinkAPIResponse` (in `ingest/`) are a data-sharing decision: ask who
   may receive that field over the API, not only whether it is escaped.
10. Tests in `trusted/sinklib/http_test.go` and `clinician_test.go` still cover each of the above.

## What is not protected

- **The writer is the caller's.** `WriteJSON(w, ...)` sends cleartext to whatever
  `http.ResponseWriter` it is given. A logging, tracing or recording middleware that wraps `w`
  and copies bodies sees PHI (and an `httptest.ResponseRecorder` obviously does). Wrapping
  writers in the serving path is outside phicheck's reach.
- **Plain fields are not checked.** `JSONStr`, `HTMLRow` and keys/labels/titles are plain strings.
  PHI converted to a plain string earlier (or placed in a key or label) is sent. phicheck cannot
  see through that; it follows types, not data.
- **PHI in URLs.** Request paths and query strings go to access logs, proxies, browser history
  and `Referer`. A handler such as `/patients/{mrn}` has already leaked. Use opaque IDs. This
  sink adds `Referrer-Policy: no-referrer` but cannot fix URLs.
- **Headers set by the caller.** `Set-Cookie`, `Location`, `Content-Disposition` (file names!),
  custom `X-` headers and CORS headers set before or after the sink are not checked; an
  `Access-Control-Allow-Origin: *` from middleware exposes the body to any site (audit H1, CORS
  part, known limit: CORS is a deployment decision, and deleting it would break legitimate
  cross-origin clients).
- **Headers already committed** (audit H4, known limit). If middleware or the handler called
  `WriteHeader` before the sink, none of the headers above reach the wire and the sink returns
  nil: `net/http` gives no reliable way to tell. Never write the header before a response sink.
- **A policy that changes its answer** (audit H3, known limit). The sinks ask `Admits` and then
  `Concretize`; an impure policy can make `Withheld` wrong. Only `ingest/` and `trusted/` code can
  write a policy (PHI005 on `phi.Policy`), and the reviewed grants in `ingest/grant` are pure. A
  single call that returns the value and the admitted bit together needs a change in `trusted/phi`. `Content-Length`
  is set and a body-less status is refused, but other headers pass through untouched.
- **Compression side channels.** A response that mixes a secret with attacker-influenced text
  and is compressed (gzip middleware, TLS compression) can leak through its size (BREACH).
  The sink deletes a preset `Content-Encoding` but cannot stop a middleware wrapping `w` from
  compressing. Do not compress PHI responses that reflect request data, or add padding.
- **Response size and timing.** Size depends on the data (name length, number of alerts) and is
  visible to a network observer; withheld and real fields differ in length. Only a 4 MiB cap and
  depth cap exist.
- **Authorization.** The policy says which sink may see a field, not which requester. Per-user
  access control is the handler's job.
- **JSON numbers above 2^53** lose precision in JavaScript clients.
- **Invalid UTF-8** is replaced, not preserved, in both formats.
- **`sinklib.Log`** defaults to stdout; a destination can be registered (`docs/14-closing-holes.md`).
- **The `ClinicianUI` implementation** receives cleartext and is only as safe as its code.

## Verification

    go build -o /tmp/phicheck-sinks-http ./cmd/phicheck
    /tmp/phicheck-sinks-http ./fixtures/httphandler ./trusted/... ./ingest/...   # exit 0, no output
    /tmp/phicheck-sinks-http ./fixtures/redteam/httpplain                        # exit 1, two PHI001

`fixtures/redteam/httpplain` is annotated `// want PHI001`, so `TestRedteamCaught` keeps the
checker honest, and the CI script already excludes `fixtures/redteam`.
