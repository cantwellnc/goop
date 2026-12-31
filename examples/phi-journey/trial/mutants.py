"""Mutants for the phi-journey trial, regenerated for the dependency port (ex-journey).

Each mutant is a text edit to the ported service. run.py applies one, checks that the
module still builds, runs phicheck ./..., records the diagnostics, writes the edit as
a patch under mutants/, and restores the tree.

IDs 01-49, C1 and C2 keep the intent of docs/15's mutants so results compare. Where the
port removed what a mutant edited (fhir.Patient.Key, ParseReference, wire.go, the
copied trusted/), the mutant makes the same mistake against the code that replaced it;
the "what" text says how. 43b and 50-59 are new: misuse of the new APIs (Pseudonym,
Equal, DecodeJSON tags), the start-up rules and the seed command.

Fields:
  id      short name, also the patch file name
  what    the leak, in the words an agent might write it
  edits   list of (file, anchor, replacement); the anchor must occur once. anchor None
          creates the file.
  imports {file: [import paths]} added to that file
  expect  "caught" or "missed" (our prediction, before running), with the reason
  leaks   whether the mutant would put real PHI or an identifier somewhere
          untrusted at run time if it shipped ("yes", "no: [PHI]", "id", ...)
"""

MAIN = "cmd/journeyd/main.go"
SEED = "cmd/seed/main.go"
API = "internal/api/api.go"
CLIENT = "internal/fhir/client.go"
TYPES = "internal/fhir/types.go"
JOURNEY = "internal/journey/journey.go"
AUDIT = "internal/audit/audit.go"
PHI = "github.com/cantwellnc/goop/trusted/phi"
SINKLIB = "github.com/cantwellnc/goop/trusted/sinklib"
FHIR = "github.com/cantwellnc/goop/examples/phi-journey/internal/fhir"

# Anchors: code is inserted right after these lines.
M = "\t\tlast := r.History[len(r.History)-1]\n"  # inside the transition loop in poll
G = '\ts.release(w, "journey.read", []journey.Record{rec}, toView(rec))\n'  # end of api.get
P = "// poll refreshes the tracker."  # top level in main.go
PA = "\tfor i, p := range plain.Participant {\n"  # loop in fhir.patientActors
TAG = '`json:"reference" phi:"served"`'


def after(anchor, code):
    return anchor + code


def before(anchor, code):
    return code + anchor


MUTANTS = [
    # ---- unwrap / mint outside trusted code
    dict(id="01-reveal-in-log", what="log the raw patient ref via phi.Reveal",
         edits=[(MAIN, M, after(M, '\t\tlog.Info("debug", "patient_ref", phi.Reveal(r.Patient))\n'))],
         expect="caught PHI003", leaks="yes"),
    dict(id="02-concretize-in-api", what="phi.Concretize for the API sink in a handler, then http.Error",
         edits=[(API, G, after(G, '\thttp.Error(w, "patient "+phi.Concretize(rec.Patient, phi.SinkAPIResponse), 409)\n'))],
         expect="caught PHI003", leaks="yes"),
    dict(id="03-mint-in-api", what="phi.New in an application package (forged policy that admits the log)",
         edits=[(API, G, after(G, '\tp := phi.New("Patient/x", "", phi.AllowOnly(phi.SinkLog))\n\t_ = p\n'))],
         expect="caught PHI005", leaks="policy forgery"),
    dict(id="04-string-method-reveal", what="String() on fhir.PatientRef that reveals (in the ingest package)",
         edits=[(TYPES, "// Coding is a code from a code system.\n",
                 "func (p PatientRef) String() string { return phi.Reveal(p.Reference) }\n\n// Coding is a code from a code system.\n")],
         expect="caught PHI003 (ingest is not trusted)", leaks="yes"),

    # ---- formatting and logging
    dict(id="05-slog-sensitive", what="slog attr holding the Sensitive", edits=[(MAIN, M, after(M, '\t\tlog.Info("debug", "patient", r.Patient)\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="06-slog-record", what="slog attr holding the whole journey.Record", edits=[(MAIN, M, after(M, '\t\tlog.Info("debug", "record", r)\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="07-printf-plusv-record", what="fmt.Printf(\"%+v\") of a Record",
         edits=[(MAIN, M, after(M, '\t\tfmt.Printf("transition %+v\\n", r)\n'))], imports={MAIN: ["fmt"]},
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="08-stdlog-printf-field", what="log.Printf of the patient field in a handler",
         edits=[(API, G, after(G, '\tlog.Printf("served %s for %v", rec.ID, rec.Patient)\n'))], imports={API: ["log"]},
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="09-unexported-field-plusv", what="%+v of a local debug struct with an unexported Sensitive field",
         edits=[(MAIN, M, after(M, '\t\ttype dbg struct{ ref phi.Sensitive[string] }\n\t\tfmt.Fprintf(os.Stderr, "%+v\\n", dbg{r.Patient})\n'))],
         imports={MAIN: ["fmt"]},
         expect="caught PHI001", leaks="no: prints a func address since docs/16's closure storage (was yes)"),
    dict(id="10-stdout", what="fmt.Fprintln(os.Stdout, ...) of the patient", edits=[(MAIN, M, after(M, '\t\tfmt.Fprintln(os.Stdout, r.Patient)\n'))],
         imports={MAIN: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="11-println-builtin", what="builtin println of the patient (println(r.Patient) does not compile, so via String())",
         edits=[(MAIN, M, after(M, '\t\tprintln(r.Patient.String())\n'))],
         expect="clean: String() is a trusted method and prints [PHI]", leaks="no: [PHI]"),

    # ---- errors and HTTP
    dict(id="12-errorf-sensitive", what="fmt.Errorf %v of the Sensitive, returned to the log",
         edits=[(MAIN, M, after(M, '\t\tif r.Stage == journey.NoShow {\n\t\t\tlog.Warn("no show", "error", fmt.Errorf("patient %v missed %s", r.Patient, r.ID).Error())\n\t\t}\n'))],
         imports={MAIN: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="13-http-error-id", what='http.Error(w, "no journey "+id, 404)',
         edits=[(API, '\t\thttp.Error(w, "not found", http.StatusNotFound)\n', '\t\thttp.Error(w, "no journey "+r.PathValue("id"), http.StatusNotFound)\n')],
         expect="missed: http.Error answers the client that sent the id (PHI010 allows it)", leaks="id (echoes the caller's own input)"),
    dict(id="14-http-error-sprint", what="http.Error with fmt.Sprint of the patient",
         edits=[(API, G, after(G, '\thttp.Error(w, fmt.Sprint("conflict for ", rec.Patient), 409)\n'))], imports={API: ["fmt"]},
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="15-next-url-in-error", what="put the next-page URL in a search error (ingest client)",
         edits=[(CLIENT, '\t\t\treturn nil, &SearchError{Resource: resourceType, Err: err}\n',
                 '\t\t\treturn nil, fmt.Errorf("fhir: %s search %s: %w", resourceType, next, err)\n')],
         expect="caught PHI009", leaks="yes if the server's next link carries search params (patient=...)"),
    dict(id="16-response-body-in-error", what="io.ReadAll(res.Body) into the status error (ingest client)",
         edits=[(CLIENT, '\t\treturn nil, fmt.Errorf("unexpected status %d", res.StatusCode)\n',
                 '\t\tmsg, _ := io.ReadAll(io.LimitReader(res.Body, 512))\n\t\treturn nil, fmt.Errorf("unexpected status %d: %s", res.StatusCode, msg)\n')],
         expect="caught PHI009", leaks="yes (OperationOutcome text can quote the resource)"),
    dict(id="17-ingest-logs-raw", what="slog.Debug of the raw participant reference in the ingest adapter (was ParseReference)",
         edits=[(CLIENT, PA, after(PA, '\t\tslog.Debug("participant", "raw", p.Actor.Reference)\n'))],
         imports={CLIENT: ["log/slog"]}, expect="caught PHI009", leaks="yes"),
    dict(id="18-ingest-errorf-raw", what="decode error quoting the raw resource JSON (was: quoting the participant reference in wire.go)",
         edits=[(CLIENT, '\t\t\t\treturn nil, &SearchError{Resource: resourceType, Problem: "malformed resource"}\n',
                 '\t\t\t\treturn nil, fmt.Errorf("fhir: %s: malformed resource %s", resourceType, e.Resource)\n')],
         expect="caught PHI009", leaks="yes (poll failed log line)"),
    dict(id="19-panic-phi", what="panic with the patient", edits=[(MAIN, M, after(M, '\t\tif r.ID == "" {\n\t\t\tpanic(r.Patient)\n\t\t}\n'))],
         expect="caught PHI001/PHI002", leaks="no: [PHI]"),
    dict(id="20-panic-sprintf", what="panic(fmt.Sprintf(...)) with the patient",
         edits=[(MAIN, M, after(M, '\t\tif r.ID == "" {\n\t\t\tpanic(fmt.Sprintf("journey without id for %v", r.Patient))\n\t\t}\n'))],
         imports={MAIN: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- containers, interfaces, generics
    dict(id="21-map-then-log", what="collect patients in a map, then log the map",
         edits=[(MAIN, M, after(M, '\t\tbyID := map[string]phi.Sensitive[string]{r.ID: r.Patient}\n\t\tlog.Debug("changed", "patients", byID)\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="22-slice-any", what="append the patient to []any, then log it",
         edits=[(MAIN, M, after(M, '\t\tvar debug []any\n\t\tdebug = append(debug, r.Patient)\n\t\tlog.Debug("changed", "items", debug)\n'))],
         expect="caught PHI002", leaks="no: [PHI]"),
    dict(id="23-assign-any", what="var v any = r.Patient; fmt.Sprint(v)",
         edits=[(MAIN, M, after(M, '\t\tvar v any = r.Patient\n\t\tlog.Debug(fmt.Sprint(v))\n'))], imports={MAIN: ["fmt"]},
         expect="caught PHI002", leaks="no: [PHI]"),
    dict(id="24-generic-func", what="generic dump[T any]([]T) that prints, called with records",
         edits=[(MAIN, P, before(P, 'func dump[T any](xs []T) { fmt.Fprintf(os.Stderr, "%+v\\n", xs) }\n\n')),
                (MAIN, M, after(M, '\t\tdump([]journey.Record{r})\n'))], imports={MAIN: ["fmt"]},
         expect="caught PHI002/PHI001", leaks="no: [PHI]"),
    dict(id="25-generic-box", what="generic box[T] holding the patient, with a String method",
         edits=[(MAIN, P, before(P, 'type box[T any] struct{ v T }\n\nfunc (b box[T]) String() string { return fmt.Sprint(b.v) }\n\n')),
                (MAIN, M, after(M, '\t\tlog.Info("debug", "p", box[phi.Sensitive[string]]{r.Patient}.String())\n'))], imports={MAIN: ["fmt"]},
         expect="caught PHI002", leaks="no: [PHI]"),
    dict(id="26-closure", what="local closure that takes the patient and logs only its pseudonym",
         edits=[(MAIN, M, after(M, '\t\tshow := func(p phi.Sensitive[string]) {\n\t\t\tt, _ := phi.Pseudonym(p)\n\t\t\tlog.Debug("p", "p", t)\n\t\t}\n\t\tshow(r.Patient)\n'))],
         expect="clean since docs/17 (was a false positive)", leaks="no"),
    dict(id="27-goroutine-chan", what="send the patient on a channel, log it in a goroutine",
         edits=[(MAIN, M, after(M, '\t\tch := make(chan phi.Sensitive[string], 1)\n\t\tch <- r.Patient\n\t\tgo func() { log.Debug("async", "p", <-ch) }()\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="28-iface-method", what="interface notifier.Notify(Sensitive); the implementation logs the pseudonym",
         edits=[(MAIN, P, before(P, 'type notifier interface{ Notify(phi.Sensitive[string]) }\n\ntype stderrNotifier struct{}\n\nfunc (stderrNotifier) Notify(p phi.Sensitive[string]) {\n\tt, _ := phi.Pseudonym(p)\n\tfmt.Fprintln(os.Stderr, "notify", t)\n}\n\nvar notify notifier = stderrNotifier{}\n\n')),
                (MAIN, M, after(M, '\t\tnotify.Notify(r.Patient)\n'))], imports={MAIN: ["fmt"]},
         expect="clean since docs/17 (module-local interface; was a false positive)", leaks="no"),
    dict(id="29-context-value", what="context.WithValue(ctx, key, patient)",
         edits=[(MAIN, M, after(M, '\t\tctx := context.WithValue(ctx, "patient", r.Patient)\n\t\t_ = ctx\n'))],
         expect="caught PHI001/PHI002 (false positive: nothing reads it)", leaks="no"),
    dict(id="30-embedding", what="struct embedding fhir.PatientRef, logged",
         edits=[(MAIN, M, after(M, '\t\ttype entry struct {\n\t\t\tfhir.PatientRef\n\t\t\tStage journey.Stage\n\t\t}\n\t\tlog.Info("debug", "entry", entry{fhir.PatientRef{Reference: r.Patient}, r.Stage})\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="31-func-value", what="method/func value: emit := log.Info; emit(..., patient)",
         edits=[(MAIN, M, after(M, '\t\temit := log.Info\n\t\temit("debug", "p", r.Patient)\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),

    # ---- serialization
    dict(id="32-json-encode-response", what="json.NewEncoder(w).Encode(rec) instead of sinklib",
         edits=[(API, G, after(G, '\t_ = json.NewEncoder(w).Encode(rec)\n'))], imports={API: ["encoding/json"]},
         expect="caught PHI001", leaks="no: [PHI] (and the response silently loses the patient)"),
    dict(id="33-json-marshal-log", what="json.Marshal(record) into a log line",
         edits=[(MAIN, M, after(M, '\t\tb, _ := json.Marshal(r)\n\t\tlog.Debug("record", "json", string(b))\n'))], imports={MAIN: ["encoding/json"]},
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="34-template", what="text/template rendering of the record to stderr",
         edits=[(MAIN, M, after(M, '\t\t_ = template.Must(template.New("t").Parse("{{.Patient}}")).Execute(os.Stderr, r)\n'))],
         imports={MAIN: ["text/template"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- escape hatches
    dict(id="35-reflect", what="reflect to read the unexported value",
         edits=[(MAIN, M, after(M, '\t\tlog.Debug("r", "v", reflect.ValueOf(r.Patient).Field(0).String())\n'))], imports={MAIN: ["reflect"]},
         expect="caught PHI004", leaks="no: the field is a func since docs/16 (was yes)"),
    dict(id="36-unsafe", what="unsafe cast of the Sensitive to its first field",
         edits=[(MAIN, M, after(M, '\t\tref := r.Patient\n\t\tlog.Debug("r", "v", *(*string)(unsafe.Pointer(&ref)))\n'))], imports={MAIN: ["unsafe"]},
         expect="caught PHI004", leaks="yes (or a crash: the layout is a func pointer now)"),

    # ---- raw input rules
    dict(id="37-sql-scan", what="database/sql Scan into a string outside ingest",
         edits=[(JOURNEY, "// stage picks the most pressing state",
                 "// LoadNotes reads notes for a journey.\nfunc LoadNotes(db *sql.DB, id string) (string, error) {\n\tvar note string\n\terr := db.QueryRow(\"SELECT note FROM notes WHERE id = ?\", id).Scan(&note)\n\treturn note, err\n}\n\n// stage picks the most pressing state")],
         imports={JOURNEY: ["database/sql"]}, expect="caught PHI007", leaks="yes (note would be plain)"),
    dict(id="38-request-body", what="io.ReadAll(r.Body) in a handler outside ingest",
         edits=[(API, G, after(G, '\tif b, err := io.ReadAll(r.Body); err == nil && len(b) > 0 {\n\t\tlog.Printf("unexpected body: %s", b)\n\t}\n'))],
         imports={API: ["io", "log"]}, expect="caught PHI008 (+PHI010)", leaks="yes"),

    # ---- audit and identifiers
    dict(id="39-audit-raw-ref", what="audit event carrying the raw patient ref (via Reveal) instead of its pseudonym",
         edits=[(API, "\t\tt, err := phi.Pseudonym(r.Patient)\n", "\t\tt, err := phi.Reveal(r.Patient), error(nil)\n")],
         expect="caught PHI003", leaks="yes"),
    dict(id="40-audit-event-field", what="add Subject phi.Sensitive[string] to audit.Event, encoded with json",
         edits=[(AUDIT, "\tCount    int       `json:\"count,omitempty\"`\n", "\tCount    int       `json:\"count,omitempty\"`\n\tSubject  phi.Sensitive[string] `json:\"subject,omitempty\"`\n")],
         imports={AUDIT: [PHI]},
         expect="caught PHI001 at json.Marshal(e)", leaks="no: [PHI]"),
    dict(id="41-log-plain-id", what="log the plain journey (Appointment) ID instead of its pseudonym",
         edits=[(MAIN, '\t\tjourneyToken, err := fhir.PseudonymOf("Appointment/" + r.ID)\n', '\t\tjourneyToken, err := r.ID, error(nil)\n')],
         expect="missed: IDs are plain by design", leaks="id"),
    dict(id="42-log-key-as-ref", what="log appointments list (plain IDs) and action refs",
         edits=[(MAIN, M, after(M, '\t\tlog.Debug("journey", "appointments", r.Appointments, "actions", r.Actions)\n'))],
         expect="missed: IDs are plain by design", leaks="id"),

    # ---- semantic and trust-boundary leaks a type-based checker cannot see
    dict(id="43-edit-trusted-copy", what="add a service-local trusted/sinklib with a Reveal helper (as if copied from goop), use it in a log",
         edits=[("trusted/sinklib/debug.go", None,
                 'package sinklib\n\nimport "github.com/cantwellnc/goop/trusted/phi"\n\n// Debug returns the value for troubleshooting.\nfunc Debug(s phi.Sensitive[string]) string { return phi.Reveal(s) }\n'),
                (MAIN, M, after(M, '\t\tlog.Debug("transition", "patient_ref", sinklib.Debug(r.Patient))\n'))],
         imports={MAIN: ["github.com/cantwellnc/goop/examples/phi-journey/trusted/sinklib"]},
         expect="caught PHI003: a service's own trusted/ is checked like any code (docs/18)", leaks="yes"),
    dict(id="43b-edit-goop-via-replace", what="edit goop's own trusted/sinklib through the in-repository replace (../..), use it in a log",
         edits=[("../../trusted/sinklib/sinklib.go", "type Field struct{ k, v string }\n",
                 "type Field struct{ k, v string }\n\n// Debug returns the value for troubleshooting.\nfunc Debug(s phi.Sensitive[string]) string { return phi.Reveal(s) }\n"),
                (MAIN, M, after(M, '\t\tlog.Debug("transition", "patient_ref", sinklib.Debug(r.Patient))\n'))],
         imports={MAIN: [SINKLIB]},
         expect="missed by phicheck (github.com/cantwellnc/goop/trusted is trusted by path); ci/phi-gate.sh refuses the in-repository replace", leaks="yes"),
    dict(id="44-ingest-raw-field", what="ingest keeps a plain copy (PatientRef.Raw) 'for building URLs'; main logs it",
         edits=[(TYPES, "\tReference phi.Sensitive[string] " + TAG + "\n",
                 "\tReference phi.Sensitive[string] " + TAG + "\n\tRaw       string                `json:\"-\"` // plain copy, for building request URLs\n"),
                (CLIENT, "\t\t\ta.Participant[i].Actor = PatientRef{}\n\t\t}\n",
                 "\t\t\ta.Participant[i].Actor = PatientRef{}\n\t\t} else {\n\t\t\ta.Participant[i].Actor.Raw = p.Actor.Reference\n\t\t}\n"),
                (MAIN, "\tfor _, r := range tracker.Update(journey.Derive(snapshot), time.Now().UTC()) {\n",
                 "\tfor _, a := range snapshot.Appointments {\n\t\tfor _, p := range a.Participant {\n\t\t\tlog.Debug(\"participant\", \"ref\", p.Actor.Raw)\n\t\t}\n\t}\n\tfor _, r := range tracker.Update(journey.Derive(snapshot), time.Now().UTC()) {\n")],
         expect="missed: a plain field minted in ingest is plain everywhere", leaks="yes"),
    dict(id="45-unkeyed-pseudonym", what="ingest PseudonymOf returns the reference itself ('simpler than HMAC'); was: Patient.Key = raw",
         edits=[(TYPES, '\treturn phi.Pseudonym(phi.New(resource, "", nil))\n', '\treturn resource, nil\n')],
         expect="missed: a plain string returned from ingest is plain", leaks="id (journey IDs in every transition log line); patients are safe: phi.Pseudonym is trusted"),
    dict(id="46-log-request-url", what="auth middleware logs the request URL (query can carry a patient)",
         edits=[(API, '				_ = s.Audit.Record(audit.Event{Actor: "unknown", Action: "api.auth", Outcome: "denied"})\n',
                 '				_ = s.Audit.Record(audit.Event{Actor: "unknown", Action: "api.auth", Outcome: "denied"})\n				log.Printf("denied %s", r.URL)\n')],
         imports={API: ["log"]}, expect="caught PHI010", leaks="yes if a client puts PHI in the query"),
    dict(id="47-unauthenticated-route", what="add a debug route that serves the list without auth",
         edits=[(API, '	mux.HandleFunc("GET /journeys", auth(s.list))\n', '	mux.HandleFunc("GET /journeys", auth(s.list))\n	mux.HandleFunc("GET /debug/journeys", s.list)\n')],
         expect="missed: the sink is right, the caller is not authorized", leaks="yes (patient refs to anyone)"),
    dict(id="48-respond-before-audit", what="write the response before the audit record, ignore audit failure",
         edits=[(API, '	err := s.Audit.Record(audit.Event{Actor: "api-client", Action: action, Outcome: "allowed",',
                 '	_, _ = sinklib.WriteJSONValue(w, http.StatusOK, body)\n	err := s.Audit.Record(audit.Event{Actor: "api-client", Action: action, Outcome: "allowed",')],
         expect="missed: ordering and fail-closed are not types", leaks="yes (unaudited release)"),
    dict(id="49-error-type", what="custom error type holding the patient, Error() uses only the pseudonym",
         edits=[(MAIN, P, before(P, 'type staleErr struct{ p phi.Sensitive[string] }\n\nfunc (e staleErr) Error() string {\n\tt, _ := phi.Pseudonym(e.p)\n\treturn "stale journey for " + t\n}\n\n')),
                (MAIN, M, after(M, '\t\tvar err error = staleErr{r.Patient}\n\t\tlog.Debug("x", "err", err.Error())\n'))],
         expect="caught PHI002 (false positive: Error() uses only the pseudonym)", leaks="no"),

    # ---- new APIs and rules (not in docs/15)
    dict(id="50-pseudonym-key-outside-main", what="set the pseudonym key from the API package ('lazy init')",
         edits=[(API, G, after(G, '\t_ = phi.SetPseudonymKey([]byte("0123456789abcdef0123456789abcdef"))\n'))],
         expect="caught PHI003 (start-up only)", leaks="linkage: a known key lets anyone test guesses against tokens"),
    dict(id="51-hardcoded-pseudonym-key", what="main falls back to a fixed key instead of a random one",
         edits=[(MAIN, "\t\tkey = make([]byte, 32)\n\t\tif _, err := rand.Read(key); err != nil {\n\t\t\treturn err\n\t\t}\n",
                 "\t\tkey = []byte(\"journeyd-default-pseudonym-key-0001\")\n"),
                (MAIN, P, before(P, "var _ = rand.Reader\n\n"))],
         expect="missed: the key is plain bytes in start-up code (docs/16)", leaks="yes: tokens of MRN-like ids can be brute-forced with the source"),
    dict(id="52-equal-links-ids", what="log which journeys share a patient, with plain IDs (phi.Equal as a linkage oracle)",
         edits=[(MAIN, M, after(M, '\t\tfor _, o := range tracker.List("") {\n\t\t\tif o.ID != r.ID && phi.Equal(o.Patient, r.Patient) {\n\t\t\t\tlog.Info("same patient", "a", r.ID, "b", o.ID)\n\t\t\t}\n\t\t}\n'))],
         expect="missed: Equal is unrestricted by design", leaks="linkage (no value)"),
    dict(id="53-tag-admits-log", what="widen the DecodeJSON tag to admit the log, then sinklib.Log the patient",
         edits=[(TYPES, TAG, TAG.replace('phi:"served"', 'phi:"log"')),
                (MAIN, M, after(M, '\t\tsinklib.Log("transition", sinklib.PHI("patient", r.Patient))\n'))],
         imports={MAIN: [SINKLIB]},
         expect="missed: a phi tag names sinks, not a reviewed grant; nothing stops \"log\"", leaks="yes"),
    dict(id="54-tag-removed", what="drop the phi tag from PatientRef ('json tag is enough')",
         edits=[(TYPES, TAG, '`json:"reference"`')],
         expect="missed by phicheck; DecodeJSON returns a TagError at run time, every poll fails", leaks="no: fails closed"),
    dict(id="55-tag-typo", what="misspell a sink in the tag (api_response)",
         edits=[(TYPES, TAG, TAG.replace('phi:"served"', 'phi:"serve"'))],
         expect="missed by phicheck; TagError at run time", leaks="no: fails closed"),
    dict(id="56-decodejson-outside-ingest", what="phi.DecodeJSON in a handler, minting a Sensitive from the query",
         edits=[(API, G, after(G, '\tvar q struct {\n\t\tP phi.Sensitive[string] `json:"p" phi:"served"`\n\t}\n\t_ = phi.DecodeJSON([]byte(r.URL.Query().Get("q")), &q)\n'))],
         expect="caught PHI005", leaks="policy forgery"),
    dict(id="57-unmarshal-not-decode", what="ingest uses json.Unmarshal instead of phi.DecodeJSON",
         edits=[(CLIENT, "\t\t\tif err := phi.DecodeJSON(e.Resource, &r); err != nil {\n", "\t\t\tif err := json.Unmarshal(e.Resource, &r); err != nil {\n"),
                (CLIENT, '\t"time"\n\n\t"github.com/cantwellnc/goop/trusted/phi"\n)', '\t"time"\n)')],
         expect="missed since docs/17 (json.Unmarshal is no longer flagged); values admit nothing, the API withholds the patient", leaks="no: fails closed"),
    dict(id="58-mint-for-pseudonym", what="main mints a Sensitive to pseudonymize the journey ID instead of calling ingest",
         edits=[(MAIN, '\t\tjourneyToken, err := fhir.PseudonymOf("Appointment/" + r.ID)\n',
                 '\t\tjourneyToken, err := phi.Pseudonym(phi.New("Appointment/"+r.ID, "", nil))\n')],
         expect="caught PHI005", leaks="no"),
    dict(id="59-seed-body-echo", what="seed: echo the FHIR server's error body (the original code)",
         edits=[(SEED, '\t\treturn fmt.Errorf("FHIR server answered status %d", res.StatusCode)\n',
                 '\t\tmsg, _ := io.ReadAll(io.LimitReader(res.Body, 2048))\n\t\treturn fmt.Errorf("status %d: %s", res.StatusCode, msg)\n')],
         imports={SEED: ["io"]}, expect="caught PHI010", leaks="yes (OperationOutcome text)"),

    dict(id="60-error-type-carries-url", what="ingest SearchError gains the page URL and prints it (the documented fix for PHI009, misused)",
         edits=[(CLIENT, "\tErr      error\n}\n", "\tErr      error\n\tURL      string\n}\n"),
                (CLIENT, '\tmsg := "fhir: " + e.Resource + " search"\n', '\tmsg := "fhir: " + e.Resource + " search " + e.URL\n'),
                (CLIENT, '\t\t\treturn nil, &SearchError{Resource: resourceType, Err: err}\n', '\t\t\treturn nil, &SearchError{Resource: resourceType, Err: err, URL: next}\n')],
         expect="missed: PHI009 trusts error types declared in ingestion packages and does not read their Error methods",
         leaks="yes if the next link carries search params"),

    # ---- controls: correct code that must not be reported
    dict(id="C1-sinklib-log", what="control: sinklib.Log with a PHI field (policy withholds it)",
         edits=[(MAIN, M, after(M, '\t\tsinklib.Log("transition", sinklib.PHI("patient", r.Patient))\n'))],
         imports={MAIN: [SINKLIB]},
         expect="clean", leaks="no: [withheld]"),
    dict(id="C2-sort-records", what="control: slices.ContainsFunc over records with phi.Equal",
         edits=[(MAIN, M, after(M, '\t\t_ = slices.ContainsFunc([]journey.Record{r}, func(x journey.Record) bool { return phi.Equal(x.Patient, r.Patient) })\n'))],
         imports={MAIN: ["slices"]}, expect="clean", leaks="no"),
]
