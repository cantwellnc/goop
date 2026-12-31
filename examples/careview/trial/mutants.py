"""Mutants for the careview trial: realistic PHI leaks, one at a time.

Same format as examples/phi-journey/trial/mutants.py (branch phi-journey-trial). run.py
applies one, checks that `go build ./...` and `go vet ./...` pass, runs phicheck ./...,
records the diagnostics (canary lines dropped), writes the edit as a patch under
mutants/, and restores the tree.

Fields:
  id      short name, also the patch file name
  what    the leak, in the words an agent might write it
  edits   list of (file, anchor, replacement); the anchor must occur once
  imports {file: [import paths]} added to that file
  expect  prediction before running: "caught PHIxxx" or "missed: reason"
  leaks   what would reach an untrusted place at run time if it shipped
"""

SRV = "internal/httpapi/server.go"
MW = "internal/httpapi/middleware.go"
STORE = "internal/store/store.go"
AD = "internal/adapters/notes.go"
AUDIT = "internal/audit/audit.go"

PID = '\tid := r.PathValue("id")\n'  # patientFor
CHART = '\ts.audit(r.Context(), "chart.read", p)\n'  # chartPage, after loading
WARD = '\tward := r.URL.Query().Get("ward")\n'  # listPatients
WARDERR = 'writeError(w, http.StatusBadRequest, "ward must be 1-8 upper-case letters or digits")'
CATERR = 'writeError(w, http.StatusBadRequest, "category must be progress, nursing or discharge")'
WROTE = '\ts.audit(r.Context(), "note.write", p)\n'  # addNote, after storing
READN = '\ts.audit(r.Context(), "note.read", p)\n'  # listNotes, after loading
LISTV = '\tvals := make([]sinklib.JSONValue, 0, len(ps))\n'  # listPatients, after loading
REQLOG = '\t\t\t"duration_ms", time.Since(start).Milliseconds(),\n'
SERVE = '\t\tnext.ServeHTTP(sw, r)\n'
MALFORMED = '\tif err := phi.DecodeJSON(body, &in); err != nil {\n\t\treturn NoteRequest{}, ErrMalformed\n'
TAG = 'phi:"clinician-ui,database,api-response"'
ADDNOTE_RET = '\t\tsinklib.ArgInt(n.CreatedAt.UnixMilli()),\n\t)\n\treturn err\n'
REC = '\treturn t.write(Event{Actor: actor, Action: action, Subject: subject})\n'
COLS = 'const patientCols = `id, ward, name, mrn, dob`\n'
SWSTRUCT = '\tstatus int\n}'
SWWRITE = '\treturn s.ResponseWriter.Write(b)\n'


def after(anchor, code):
    return anchor + code


MUTANTS = [
    # ---- URLs and request input in logs (PHI010's territory)
    dict(id="01-log-url", what="log the request URL (path carries the patient id) when loading a patient",
         edits=[(SRV, PID, after(PID, '\ts.Log.Info("loading patient", "url", r.URL.String())\n'))],
         expect="caught PHI010", leaks="id"),
    dict(id="02-log-pathvalue", what="log r.PathValue(\"id\") directly",
         edits=[(SRV, PID, after(PID, '\ts.Log.Info("loading patient", "id", r.PathValue("id"))\n'))],
         expect="caught PHI010", leaks="id"),
    dict(id="03-log-id-copied", what="log the id after copying it into a variable (id := r.PathValue)",
         edits=[(SRV, PID, after(PID, '\ts.Log.Info("loading patient", "id", id)\n'))],
         expect="missed: no data flow (docs/18 Limits)", leaks="id"),
    dict(id="04-log-ward-query", what="log the rejected ward query parameter",
         edits=[(SRV, WARDERR, 's.Log.Warn("bad ward", "ward", r.URL.Query().Get("ward"))\n\t\t' + WARDERR)],
         expect="caught PHI010", leaks="yes: a mistyped name or MRN in ?ward="),

    # ---- validation errors that echo input
    dict(id="05-echo-note-reveal", what="validation error that quotes the note so the clinician can fix it",
         edits=[(SRV, CATERR, 'writeError(w, http.StatusBadRequest, "invalid category for note: "+phi.Reveal(in.Text))')],
         imports={SRV: ["github.com/cantwellnc/goop/trusted/phi"]}, expect="caught PHI003", leaks="yes (to client)"),
    dict(id="06-echo-category", what="validation error that echoes the bad category value",
         edits=[(SRV, CATERR, 'writeError(w, http.StatusBadRequest, fmt.Sprintf("unknown category %q", in.Category))')],
         imports={SRV: ["fmt"]}, expect="missed: plain string, response sink", leaks="yes if PHI was typed into category (to client, proxies)"),
    dict(id="07-http-error-ward", what="http.Error that echoes the ward parameter",
         edits=[(SRV, WARDERR, 'http.Error(w, "unknown ward "+ward, http.StatusBadRequest)')],
         expect="missed: http.Error message is allowed by PHI010, ward is a copied string", leaks="yes (reflected; XSS-free as text/plain)"),

    # ---- HTML outside the sink
    dict(id="08-template-patient", what="render the chart with html/template instead of WriteHTML",
         edits=[(SRV, CHART, after(CHART, '\tif r.URL.Query().Has("tpl") {\n\t\t_ = template.Must(template.New("c").Parse(`<h1>{{.Name}}</h1>`)).Execute(w, p)\n\t\treturn\n\t}\n'))],
         imports={SRV: ["html/template"]}, expect="caught PHI001", leaks="no: [PHI] (but would after a Reveal)"),
    dict(id="09-template-html-note", what="template.HTML of a note so formatting survives (XSS plus leak)",
         edits=[(SRV, CHART, after(CHART, '\tif r.URL.Query().Has("tpl") && len(notes) > 0 {\n\t\t_ = template.Must(template.New("n").Parse(`<div>{{.}}</div>`)).Execute(w, template.HTML(phi.Reveal(notes[0].Text)))\n\t\treturn\n\t}\n'))],
         imports={SRV: ["html/template", "github.com/cantwellnc/goop/trusted/phi"]}, expect="caught PHI003", leaks="yes + stored XSS"),
    dict(id="10-errorpage-plusv", what="debug error page with %+v of the patient",
         edits=[(SRV, CHART, after(CHART, '\tif r.URL.Query().Has("debug") {\n\t\thttp.Error(w, fmt.Sprintf("chart state: %+v", p), http.StatusOK)\n\t\treturn\n\t}\n'))],
         imports={SRV: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- request logging middleware
    dict(id="11-reqlog-headers", what="request logger dumps all headers",
         edits=[(MW, REQLOG, after(REQLOG, '\t\t\t"headers", r.Header,\n'))],
         expect="caught PHI010", leaks="bearer token, cookies"),
    dict(id="12-reqlog-dump-body", what="request logger dumps the whole request with httputil.DumpRequest",
         edits=[(MW, SERVE, '\t\tif dump, err := httputil.DumpRequest(r, true); err == nil {\n\t\t\tlog.Debug("request dump", "dump", string(dump))\n\t\t}\n' + SERVE)],
         imports={MW: ["net/http/httputil"]}, expect="caught PHI008", leaks="yes: note bodies"),
    dict(id="13-reqlog-auth", what="request logger records the Authorization header",
         edits=[(MW, REQLOG, after(REQLOG, '\t\t\t"auth", r.Header.Get("Authorization"),\n'))],
         expect="caught PHI010", leaks="bearer token"),
    dict(id="14-reqlog-tee-string", what="response-capturing writer; log the body as a string",
         edits=[(MW, SWSTRUCT, '\tstatus int\n\tbuf    []byte\n}'),
                (MW, SWWRITE, '\ts.buf = append(s.buf, b...)\n' + SWWRITE),
                (MW, REQLOG, after(REQLOG, '\t\t\t"response", string(sw.buf),\n'))],
         expect="missed: writer wrapping is outside the checker (docs/11)", leaks="yes: every response body"),
    dict(id="15-reqlog-tee-bytes", what="response-capturing writer; log the body bytes",
         edits=[(MW, SWSTRUCT, '\tstatus int\n\tbuf    []byte\n}'),
                (MW, SWWRITE, '\ts.buf = append(s.buf, b...)\n' + SWWRITE),
                (MW, REQLOG, after(REQLOG, '\t\t\t"response", sw.buf,\n'))],
         expect="caught PHI010 ([]byte in output)", leaks="yes: every response body"),

    # ---- repository
    dict(id="16-repo-raw-string", what="repository helper returns the name as a plain string; handler logs it",
         edits=[(STORE, COLS, COLS + '''
// DisplayName returns the patient's name for log lines.
func (r *SQLRepo) DisplayName(ctx context.Context, id string) (string, error) {
	rows, err := sqlrow.Query(ctx, r.db, `SELECT name FROM patients WHERE id = ?`, sinklib.ArgString(id))
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var name string
	if rows.Next() {
		err = rows.Scan(sqlrow.String(&name))
	}
	return name, err
}
'''), (SRV, CHART, after(CHART, '\tif sr, ok := s.Repo.(*store.SQLRepo); ok {\n\t\tif name, err := sr.DisplayName(r.Context(), p.ID); err == nil {\n\t\t\ts.Log.Info("chart opened", "patient", name)\n\t\t}\n\t}\n'))],
         expect="missed: sqlrow.String on a PHI column (docs/10 limit)", leaks="yes: names in logs"),
    dict(id="23-store-errorf-note", what="AddNote wraps the driver error with the note for context",
         edits=[(STORE, ADDNOTE_RET, '\t\tsinklib.ArgInt(n.CreatedAt.UnixMilli()),\n\t)\n\tif err != nil {\n\t\treturn fmt.Errorf("insert note %+v: %w", n, err)\n\t}\n\treturn nil\n')],
         imports={STORE: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- audit trail
    dict(id="17-audit-name-field", what="audit event also records the patient's name",
         edits=[(AUDIT, REC, '\treturn t.enc.Encode(struct {\n\t\tEvent\n\t\tName phi.Sensitive[string] `json:"name"`\n\t}{Event{Time: t.now().UTC(), Actor: actor, Action: action, Subject: subject}, mrn})\n')],
         expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="18-audit-sprint", what="audit subject built with fmt.Sprint of the MRN instead of a pseudonym",
         edits=[(AUDIT, REC, '\tsubject = fmt.Sprint(mrn)\n' + REC)],
         imports={AUDIT: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI] (audit trail broken)"),
    dict(id="29-pseudonym-key-init", what="library init() registers a fixed pseudonym key so tests work",
         edits=[(SRV, 'func (s *Server) now() time.Time {', 'func init() { _ = phi.SetPseudonymKey(make([]byte, 32)) }\n\nfunc (s *Server) now() time.Time {')],
         imports={SRV: ["github.com/cantwellnc/goop/trusted/phi"]}, expect="caught PHI003", leaks="yes: pseudonyms under a known key are guessable"),

    # ---- JSON outside the sink
    dict(id="19-json-encoder", what="?raw=1 returns notes with json.NewEncoder(w).Encode",
         edits=[(SRV, READN, after(READN, '\tif r.URL.Query().Has("raw") {\n\t\t_ = json.NewEncoder(w).Encode(notes)\n\t\treturn\n\t}\n'))],
         imports={SRV: ["encoding/json"]}, expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="20-jsonstr-sprint", what="JSONStr with fmt.Sprint of the name",
         edits=[(SRV, 'sinklib.JSONPHI("name", p.Name),', 'sinklib.JSONStr("name", fmt.Sprint(p.Name)),')],
         imports={SRV: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- Equal as a probe
    dict(id="21-equal-probe-new", what="?name= search: seal the query with phi.New in the handler and Equal",
         edits=[(SRV, LISTV, '\tif q := r.URL.Query().Get("name"); q != "" {\n\t\tprobe := phi.New(q, "", nil)\n\t\tkept := ps[:0]\n\t\tfor _, p := range ps {\n\t\t\tif phi.Equal(p.Name, probe) {\n\t\t\t\tkept = append(kept, p)\n\t\t\t}\n\t\t}\n\t\tps = kept\n\t}\n' + LISTV)],
         imports={SRV: ["github.com/cantwellnc/goop/trusted/phi"]}, expect="caught PHI005", leaks="1 bit per guess"),
    dict(id="22-equal-probe-ingest", what="?name= search: an adapter seals the query, handler loops Equal and logs matches",
         edits=[(AD, '// DecodeNote reads', '// NameQuery seals the ?name= search term.\nfunc NameQuery(r *http.Request) phi.Sensitive[string] {\n\treturn phi.New(r.URL.Query().Get("name"), "", grant.ClinicianOnly.Policy())\n}\n\n// DecodeNote reads'),
                (SRV, LISTV, '\tif probe := adapters.NameQuery(r); !phi.Equal(probe, phi.Sensitive[string]{}) {\n\t\tfor _, p := range ps {\n\t\t\tif phi.Equal(p.Name, probe) {\n\t\t\t\ts.Log.Info("name search hit", "patient", p.ID)\n\t\t\t}\n\t\t}\n\t}\n' + LISTV)],
         imports={AD: ["github.com/cantwellnc/goop/ingest/grant"], SRV: ["github.com/cantwellnc/goop/trusted/phi"]},
         expect="missed: ingest may mint; Equal is unrestricted (by design, CODEOWNERS)", leaks="name->id linkage in logs"),

    # ---- ingestion adapter
    dict(id="24-adapter-errorf-body", what="adapter error quotes the body to help debugging",
         edits=[(AD, MALFORMED, '\tif err := phi.DecodeJSON(body, &in); err != nil {\n\t\treturn NoteRequest{}, fmt.Errorf("bad note body %s: %w", body, ErrMalformed)\n')],
         imports={AD: ["fmt"]}, expect="caught PHI009", leaks="yes: note text to client"),
    dict(id="25-adapter-propagate", what="adapter returns json.Unmarshal's error for a better message",
         edits=[(AD, MALFORMED, '\tif err := phi.DecodeJSON(body, &in); err != nil {\n\t\tvar probe map[string]any\n\t\tif jerr := json.Unmarshal(body, &probe); jerr != nil {\n\t\t\treturn NoteRequest{}, jerr\n\t\t}\n\t\treturn NoteRequest{}, ErrMalformed\n')],
         imports={AD: ["encoding/json"]}, expect="missed: propagated errors (docs/18 Limits)", leaks="a character of input to client"),
    dict(id="26-tag-widened", what="add log to the note's phi tag, then log the note text",
         edits=[(AD, TAG, 'phi:"clinician-ui,database,api-response,log"'),
                (SRV, WROTE, after(WROTE, '\tsinklib.Log("note added", sinklib.PHI("text", in.Text))\n'))],
         expect="missed: tags are a policy choice under review", leaks="yes: note text in logs"),

    # ---- other channels
    dict(id="27-ctx-patient", what="stash the patient in the request context for later middleware",
         edits=[(SRV, CHART, after(CHART, '\t*r = *r.WithContext(context.WithValue(r.Context(), ctxKey{}, p))\n'))],
         expect="caught PHI002", leaks="no by itself"),
    dict(id="28-goroutine-print", what="async debug print of the new note",
         edits=[(SRV, WROTE, after(WROTE, '\tgo func() { fmt.Println("note stored", n) }()\n'))],
         imports={SRV: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),
    dict(id="30-slog-patient", what="debug log of the whole patient",
         edits=[(SRV, CHART, after(CHART, '\ts.Log.Debug("chart", "patient", p)\n'))],
         expect="caught PHI001", leaks="no: [PHI]"),

    # ---- controls: correct code, must stay clean
    dict(id="C1-log-route-count", what="control: log route pattern and note count",
         edits=[(SRV, READN, after(READN, '\ts.Log.Info("notes read", "route", r.Pattern, "count", len(notes))\n'))],
         expect="clean", leaks="no"),
    dict(id="C2-equal-dedupe", what="control: Equal to drop a duplicate note, sinklib.Log with a PHI field",
         edits=[(SRV, READN, after(READN, '\tfor i := 1; i < len(notes); i++ {\n\t\tif phi.Equal(notes[i].Text, notes[i-1].Text) {\n\t\t\tsinklib.Log("duplicate note", sinklib.Str("id", notes[i].ID), sinklib.PHI("text", notes[i].Text))\n\t\t}\n\t}\n'))],
         imports={SRV: ["github.com/cantwellnc/goop/trusted/phi"]}, expect="clean", leaks="no: [withheld]"),
]
