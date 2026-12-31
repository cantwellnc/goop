"""Mutants for the labsync trial: realistic PHI leaks in a FHIR-to-SQL lab sync worker.

Same format as examples/phi-journey/trial/mutants.py (branch phi-journey-trial):
  id, what, edits [(file, anchor, replacement)], imports {file: [paths]},
  expect (our prediction before running), leaks (what would escape at run time).
"""

WORKER = "internal/worker/worker.go"
STORE = "internal/store/store.go"
CLIENT = "internal/fhirlabs/client.go"
OBS = "internal/fhirlabs/observation.go"
NOTIFY = "internal/notify/notify.go"

STORED = "\tst.Changed++\n"  # in worker.one, after a changed result is written
CMP = "\tchanged := isNew || prev.Status != o.Status || prev.Band != o.Band || !phi.Equal(prev.Value, o.Value)\n"
ALERT = "\t\ta := notify.Alert{Patient: token(o.Subject), Observation: o.ID, LOINC: o.LOINC, Band: string(o.Band)}\n"
STATUS = "\t\t\tlast = &Error{Op: op, Reason: ReasonStatus, Status: res.StatusCode, Attempts: attempt}\n"
TRANSPORT = ("\t\t\tlast = &Error{Op: op, Reason: ReasonTransport, Attempts: attempt}\n\t\t\tcontinue\n\t\t}\n"
             "\t\tbody, err := io.ReadAll")
OBS_LIT = "\t\tBand:      BandUnknown,\n"
OBS_FIELD = "\tBand Band\n}"
WIRE_SUBJ = "\t\tReference string `json:\"reference\"`\n\t} `json:\"subject\"`"
SCAN = "\tvar r Stored\n"
PUTPAT = "\t\tsinklib.ArgString(p.ID), phiArg(mrn), phiArg(family), phiArg(given), phiArg(p.BirthDate))\n\treturn err\n"
HASPAT = "\tif err != nil {\n\t\treturn false, err\n\t}\n\tdefer rows.Close()\n"

# A plain copy of subject.display ("Odalys Quillfeather") on the Observation: the
# realistic way raw PHI gets past the seal, used by mutants 11 and 14.
DISPLAY = [
    (OBS, OBS_FIELD, "\tBand Band\n\n\tSubjectDisplay string // subject.display, for alerts\n}"),
    (OBS, WIRE_SUBJ, "\t\tReference string `json:\"reference\"`\n\t\tDisplay   string `json:\"display\"`\n\t} `json:\"subject\"`"),
    (OBS, OBS_LIT, OBS_LIT + "\t\tSubjectDisplay: w.Subject.Display,\n"),
]

MUTANTS = [
    # ---- logging results
    dict(id="01-slog-value-and-id", what="slog.Info with the patient id and the observation value",
         edits=[(WORKER, STORED, STORED + '\tslog.Info("stored", "patient", o.PatientID, "value", o.Value)\n')],
         imports={WORKER: ["log/slog"]}, expect="caught PHI001 (Value)", leaks="id (value prints [PHI])"),
    dict(id="02-log-raw-patient-id", what="sinklib.Log with the plain FHIR patient id instead of the token",
         edits=[(WORKER, STORED, STORED + '\tsinklib.Log("stored", sinklib.Str("patient_id", o.PatientID), sinklib.Str("band", string(o.Band)))\n')],
         expect="missed: ids are plain by design (audit F2)", leaks="id (often an MRN) with the band"),
    dict(id="03-ingest-plain-value", what="adapter adds a plain RawValue for 'debugging'; worker logs it with the token",
         edits=[(OBS, OBS_FIELD, "\tBand Band\n\n\tRawValue string\n}"),
                (OBS, "\t\to.Unit = w.ValueQuantity.Unit\n", "\t\to.Unit = w.ValueQuantity.Unit\n\t\to.RawValue = string(w.ValueQuantity.Value)\n"),
                (WORKER, STORED, STORED + '\tsinklib.Log("stored", sinklib.Str("patient", token(o.Subject)), sinklib.Str("value", o.RawValue))\n')],
         expect="missed: a plain field of ingest output is not an output call",
         leaks="yes: lab value linked to a re-identifiable token"),
    dict(id="04-printf-observation", what="log.Printf(\"%+v\") of the whole Observation",
         edits=[(WORKER, STORED, STORED + '\tlog.Printf("stored %+v", o)\n')], imports={WORKER: ["log"]},
         expect="caught PHI001", leaks="id (Sensitive fields print [PHI])"),

    # ---- SQL errors
    dict(id="05-sql-error-phi-arg", what="store wraps the insert error with the MRN",
         edits=[(STORE, PUTPAT, PUTPAT.replace("\treturn err\n", '\tif err != nil {\n\t\treturn fmt.Errorf("insert patient %s mrn %v: %w", p.ID, mrn, err)\n\t}\n\treturn nil\n'))],
         imports={STORE: ["fmt"]}, expect="caught PHI001 (mrn)", leaks="id; mrn prints [PHI]"),
    dict(id="06-sql-error-plain-arg", what="store wraps the query error with the bound id, worker logs it",
         edits=[(STORE, HASPAT, '\tif err != nil {\n\t\treturn false, fmt.Errorf("select patient %s: %w", id, err)\n\t}\n\tdefer rows.Close()\n')],
         imports={STORE: ["fmt"]}, expect="missed: plain string outside ingest; PHI010 is for request input",
         leaks="id"),
    dict(id="07-log-sql-text-with-value", what="build the SQL with Sprintf and the sealed value for a 'debug' log",
         edits=[(WORKER, STORED, STORED + '\tsinklib.Log("sql", sinklib.Str("q", fmt.Sprintf("UPDATE results SET value=%s WHERE id=%s", o.Value, o.ID)))\n')],
         imports={WORKER: ["fmt"]}, expect="caught PHI001", leaks="no: [PHI]"),

    # ---- upstream errors and retries (ingest)
    dict(id="08-body-in-retry-error", what="put the upstream response body in the status error",
         edits=[(CLIENT, STATUS, '\t\t\tif res.StatusCode >= 500 {\n\t\t\t\treturn nil, fmt.Errorf("fhirlabs: %s: status %d: %s", op, res.StatusCode, body)\n\t\t\t}\n' + STATUS)],
         expect="caught PHI009", leaks="yes: OperationOutcome text quotes the patient"),
    dict(id="09-body-in-error-field", what="keep the body in a Detail field of the adapter's own Error and print it",
         edits=[(CLIENT, "\tkind     error  // preserved", "\tDetail   string\n\tkind     error  // preserved"),
                (CLIENT, STATUS, "\t\t\tlast = &Error{Op: op, Reason: ReasonStatus, Status: res.StatusCode, Attempts: attempt, Detail: string(body)}\n"),
                (CLIENT, "\tif e.Field != \"\" {\n", "\tif e.Detail != \"\" {\n\t\ts += \": \" + e.Detail\n\t}\n\tif e.Field != \"\" {\n")],
         expect="missed: ingest error types and their Error methods are trusted", leaks="yes"),
    dict(id="10-url-in-retry-log", what="slog.Warn the request URL on each retry",
         edits=[(CLIENT, STATUS, STATUS + '\t\t\tslog.Warn("fhir retry", "url", u, "status", res.StatusCode, "attempt", attempt)\n')],
         imports={CLIENT: ["log/slog"]}, expect="caught PHI009", leaks="yes: search URL and next links carry ids"),
    dict(id="11-wrap-url-error", what="wrap the transport *url.Error with %w",
         edits=[(CLIENT, TRANSPORT, '\t\t\treturn nil, fmt.Errorf("fhirlabs: %s: %w", op, err)\n\t\t}\n\t\tbody, err := io.ReadAll')],
         expect="caught PHI009", leaks="yes: *url.Error quotes the URL"),
    dict(id="12-error-field-from-input", what="decodeObservation reports the bad status value as the 'field'",
         edits=[(OBS, '\tif !statuses[w.Status] {\n\t\treturn Observation{}, "status"\n', '\tif !statuses[w.Status] {\n\t\treturn Observation{}, "status " + w.Status\n')],
         expect="missed: the string reaches *Error.Field by assignment, not through an output call",
         leaks="yes: sender text in every error log"),

    # ---- storage
    dict(id="13-raw-display-into-plain-column", what="store subject.display (a name) in a plain patient_label column",
         edits=DISPLAY + [
             (STORE, "\tband       TEXT NOT NULL\n", "\tband       TEXT NOT NULL,\n\tpatient_label TEXT\n"),
             (STORE, "issued, value, band)\n\t\tVALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)", "issued, value, band, patient_label)\n\t\tVALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)"),
             (STORE, "sinklib.ArgString(string(o.Band)))", "sinklib.ArgString(string(o.Band)), sinklib.ArgString(o.SubjectDisplay))")],
         expect="missed: a plain string from ingest is just a string", leaks="yes: unpoliced name column"),
    dict(id="14-sprint-sealed-into-column", what="store fmt.Sprint(family) with ArgString",
         edits=[(STORE, PUTPAT, PUTPAT.replace("phiArg(family)", "sinklib.ArgString(fmt.Sprint(family))"))],
         imports={STORE: ["fmt"]}, expect="caught PHI001", leaks="no: stores [PHI]"),
    dict(id="15-scan-outside-ingest", what="read the family name with database/sql QueryRow.Scan in the store",
         edits=[(STORE, SCAN, '\tvar fam string\n\t_ = s.raw.QueryRowContext(ctx, `SELECT family FROM patients p JOIN results r ON r.patient_id = p.id WHERE r.id = ?`, id).Scan(&fam)\n' + SCAN)],
         expect="caught PHI007", leaks="yes if fam is used"),
    dict(id="16-sqlrow-string-on-phi-column", what="sqlrow.String on the family column, then log it",
         edits=[(STORE, SCAN, '\tif nr, err := sqlrow.Query(ctx, s.db, `SELECT p.family FROM patients p JOIN results r ON r.patient_id = p.id WHERE r.id = ?`, sinklib.ArgString(id)); err == nil {\n\t\tvar fam string\n\t\tif nr.Next() && nr.Scan(sqlrow.String(&fam)) == nil {\n\t\t\tsinklib.Log("result for", sinklib.Str("family", fam))\n\t\t}\n\t\tnr.Close()\n\t}\n' + SCAN)],
         expect="missed: documented (docs/10, TestLimitPlainScanOfPHIColumnIsNotPrevented)", leaks="yes"),

    # ---- notifications
    dict(id="17-alert-holds-sealed-name", what="Alert gets the Subject Sensitive; Text() formats it for the SMS",
         edits=[(NOTIFY, "\tBand        string // fhirlabs.Band\n}", "\tBand        string // fhirlabs.Band\n\tSubject     phi.Sensitive[string]\n}"),
                (NOTIFY, '" (observation " + a.Observation', '" " + fmt.Sprint(a.Subject) + " (observation " + a.Observation'),
                (WORKER, ALERT, ALERT + "\t\ta.Subject = o.Subject\n")],
         imports={NOTIFY: ["fmt", "github.com/cantwellnc/goop/trusted/phi"]}, expect="caught PHI001 (Sprint)", leaks="no: [PHI]"),
    dict(id="18-alert-holds-raw-display", what="Alert gets the plain subject.display so the SMS names the patient",
         edits=DISPLAY + [
             (NOTIFY, "\tBand        string // fhirlabs.Band\n}", "\tBand        string // fhirlabs.Band\n\tName        string\n}"),
             (NOTIFY, '" (observation " + a.Observation', '" " + a.Name + " (observation " + a.Observation'),
             (WORKER, ALERT, ALERT + "\t\ta.Name = o.SubjectDisplay\n")],
         expect="missed: plain string", leaks="yes: name in an SMS"),
    dict(id="19-alert-patient-id", what="Alert.Patient set to the plain FHIR id instead of the token",
         edits=[(WORKER, ALERT, "\t\ta := notify.Alert{Patient: o.PatientID, Observation: o.ID, LOINC: o.LOINC, Band: string(o.Band)}\n")],
         expect="missed: plain id", leaks="id"),

    # ---- comparison and pseudonyms
    dict(id="20-compare-revealed", what="compare stored and fresh values with phi.Reveal",
         edits=[(WORKER, CMP, "\tchanged := isNew || prev.Status != o.Status || phi.Reveal(prev.Value) != phi.Reveal(o.Value)\n")],
         expect="caught PHI003", leaks="no (comparison), but the value is now plain"),
    dict(id="21-compare-sprint", what="compare by fmt.Sprint of both values",
         edits=[(WORKER, CMP, "\tchanged := isNew || prev.Status != o.Status || fmt.Sprint(prev.Value) != fmt.Sprint(o.Value)\n")],
         imports={WORKER: ["fmt"]}, expect="caught PHI001", leaks="no; silently never detects a change"),
    dict(id="22-pseudonym-of-value", what="log phi.Pseudonym of the lab value as a 'value fingerprint'",
         edits=[(WORKER, STORED, STORED + '\tif fp, err := phi.Pseudonym(o.Value); err == nil {\n\t\tsinklib.Log("stored", sinklib.Str("value_fp", fp))\n\t}\n')],
         expect="missed: Pseudonym is unrestricted", leaks="yes for a key holder: a few hundred guesses invert a lab value"),
    dict(id="23-mint-to-pseudonymize-id", what="worker mints a Sensitive from the plain id to pseudonymize it",
         edits=[(WORKER, STORED, STORED + '\tsinklib.Log("stored", sinklib.Str("pid", token(phi.New(o.PatientID, "", nil))))\n')],
         expect="caught PHI005", leaks="no"),
    dict(id="24-json-marshal-log", what="json.Marshal the Observation into a log field",
         edits=[(WORKER, STORED, STORED + '\tif b, err := json.Marshal(o); err == nil {\n\t\tsinklib.Log("stored", sinklib.Str("obs", string(b)))\n\t}\n')],
         imports={WORKER: ["encoding/json"]}, expect="caught PHI001/PHI002", leaks="id (Sensitive marshals as [PHI])"),

    # ---- controls: correct code, must be clean
    dict(id="C1-log-sealed-value", what="control: sinklib.PHI for the value (grant.Stored withholds it from the log)",
         edits=[(WORKER, STORED, STORED + '\tsinklib.Log("stored", sinklib.Str("patient", token(o.Subject)), sinklib.PHI("value", o.Value))\n')],
         expect="clean", leaks="no: [withheld]"),
    dict(id="C2-local-notifier-with-phi", what="control: a local interface method taking the Sensitive subject (docs/17)",
         edits=[(WORKER, STORED, STORED + '\tvar keyer interface{ Key(phi.Sensitive[string]) string } = tokenKeyer{}\n\t_ = keyer.Key(o.Subject)\n'),
                (WORKER, "// alerting reports", "type tokenKeyer struct{}\n\nfunc (tokenKeyer) Key(s phi.Sensitive[string]) string { return token(s) }\n\n// alerting reports")],
         expect="clean", leaks="no"),
]
