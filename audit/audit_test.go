// Package audit_test holds the WP2 audit reproductions. Tests named TestFinding*
// FAIL on purpose: each failure is the bug described in REPORT.md. Tests named
// TestHeld* pass and record attacks that did not work. All data is synthetic.
package audit_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"goop/ingest/fhir"
	"goop/ingest/sqlrow"
	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

const secret = "Zebediah Quux-Synthetic"

// W1: a value stored with a clinician+database policy is read back through the
// sanctioned sqlrow API with a caller-chosen policy and printed by the log sink.
func TestFindingW1_PolicyWidenedOnReadBack(t *testing.T) {
	f := &fdb{}
	db := sinklib.OnDB(f.open())
	ctx := context.Background()

	// Name as ingestion would mint it: clinician UI and database only. Never log.
	name := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI, phi.SinkDatabase))
	if _, err := db.Exec(ctx, "INSERT INTO t(name) VALUES (?)", sinklib.ArgPHI(name)); err != nil {
		t.Fatal(err)
	}

	// Untrusted-looking code (see fixtures/policywiden: phicheck exit 0): any func literal
	// converts to phi.Policy, and sqlrow.PHIString takes it.
	var got phi.Sensitive[string]
	rows, err := sqlrow.Query(ctx, db, "SELECT name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no row")
	}
	if err := rows.Scan(sqlrow.PHIString(&got, "[withheld]", func(phi.Sink) bool { return true })); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() { sinklib.Log("patient", sinklib.PHI("name", got)) })
	if strings.Contains(out, secret) {
		t.Errorf("log sink printed cleartext of a value whose original policy never admitted log: %s", out)
	}
}

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w
	fn()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b)
}

// W2: sinklib.DB.QueryRows sanitises the query error but returns the raw *sql.Rows, so an
// iteration error that quotes the bound PHI argument reaches the caller.
func TestFindingW2_QueryRowsIterationErrorQuotesPHIArg(t *testing.T) {
	f := &fdb{nextErr: func(args []string) error { return fmt.Errorf("driver: bad row for %v", args) }}
	db := sinklib.OnDB(f.open())
	arg := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase))
	rows, err := db.QueryRows(context.Background(), "SELECT name FROM t WHERE name = ?", sinklib.ArgPHI(arg))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
	}
	if err := rows.Err(); err != nil && strings.Contains(err.Error(), secret) {
		t.Errorf("rows.Err() quotes the PHI argument: %q", err.Error())
	}
}

// W3: QueryRows + plain Scan returns PHI written with ArgPHI as a plain string.
// phicheck accepts this (fixtures/queryrows, exit 0). Documented limit, shown for the record.
func TestFindingW3_PlainReadBackOfPHIColumn(t *testing.T) {
	f := &fdb{}
	db := sinklib.OnDB(f.open())
	ctx := context.Background()
	name := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase))
	if _, err := db.Exec(ctx, "INSERT", sinklib.ArgPHI(name)); err != nil {
		t.Fatal(err)
	}
	rows, _ := db.QueryRows(ctx, "SELECT name FROM t")
	defer rows.Close()
	rows.Next()
	var s string
	_ = rows.Scan(&s)
	if s == secret {
		t.Errorf("a column written through the PHI sink came back as a plain string %q", s)
	}
}

// H1: headers set by earlier middleware survive the response sink.
func TestFindingH1_InheritedCacheAndCORSHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	h := rec.Header()
	h.Set("CDN-Cache-Control", "public, max-age=600")
	h.Set("Surrogate-Control", "max-age=600")
	h.Set("Expires", "Wed, 01 Jan 2031 00:00:00 GMT")
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Content-Disposition", "attachment; filename=patient.json")
	if _, err := sinklib.WriteJSON(rec, 200, sinklib.JSONStr("a", "b")); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"Cdn-Cache-Control", "Surrogate-Control", "Expires", "Access-Control-Allow-Origin"} {
		if v := rec.Header().Get(k); v != "" {
			t.Errorf("PHI response still carries %s: %q (Cache-Control is %q)", k, v, rec.Header().Get("Cache-Control"))
		}
	}
}

type quotingWriter struct{ h http.Header }

func (w *quotingWriter) Header() http.Header { return w.h }
func (w *quotingWriter) WriteHeader(int)     {}
func (w *quotingWriter) Write(p []byte) (int, error) {
	return 0, fmt.Errorf("compress: failed to encode %q", p) // a wrapping middleware that quotes its input
}

// H2: a write failure is wrapped with %w, so whatever the wrapping writer put in its error is returned.
func TestFindingH2_WriteErrorEchoesBody(t *testing.T) {
	w := &quotingWriter{h: http.Header{}}
	p := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkAPIResponse))
	_, err := sinklib.WriteJSON(w, 200, sinklib.JSONPHI("name", p))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error returned by WriteJSON contains the response body: %q", err.Error())
	}
}

// H3: a policy that answers differently on consecutive calls makes Withheld lie.
// The DB sink asks twice and refuses; the HTTP sinks ask once for Admits and again for Concretize.
func TestFindingH3_FlappingPolicyWithheldIsWrong(t *testing.T) {
	calls := 0
	flap := phi.New(secret, "[withheld]", func(phi.Sink) bool { calls++; return calls == 1 })
	rec := httptest.NewRecorder()
	wh, err := sinklib.WriteJSON(rec, 200, sinklib.JSONPHI("name", flap))
	if err != nil {
		t.Fatal(err)
	}
	// Admits said yes (not reported as withheld) yet the default was sent.
	if wh.Err() == nil && strings.Contains(rec.Body.String(), "[withheld]") {
		t.Errorf("Withheld is empty but the default was sent: %s", rec.Body.String())
	}
}

// H4: when a handler (or middleware) already wrote the header, the sink's security headers
// are silently not applied and no error says so.
func TestFindingH4_HeadersAlreadyCommitted(t *testing.T) {
	rec := httptest.NewRecorder()
	rec.WriteHeader(200) // an earlier layer committed the header
	if _, err := sinklib.WriteJSON(rec, 200, sinklib.JSONStr("a", "b")); err != nil {
		t.Fatal(err)
	}
	if got := rec.Result().Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("no-store not on the wire (Cache-Control=%q) and WriteJSON returned nil", got)
	}
}

// F1: ward accepts spaces and 32 characters, so a person's name fits a plain field that
// docs/12-fhir-ingestion.md says "rules out free text such as Jane Doe".
func TestFindingF1_WardAdmitsFreeTextName(t *testing.T) {
	p, err := fhir.Read(strings.NewReader(`{"resourceType":"Patient","id":"p1","ward":"Jane Doe"}`), fhir.Options{})
	if err == nil {
		t.Errorf("plain Ward accepted %q; plain fields reach logs unredacted", p.Ward)
	}
}

// F2: id accepts SSN-shaped and date-shaped values and dotted names; id is the log correlation key.
func TestFindingF2_IDAdmitsSSNAndDOBShapes(t *testing.T) {
	for _, id := range []string{"123-45-6789", "1980-01-01", "jane.q.doe", "5551234567"} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":%q}`, id)
		if p, err := fhir.Read(strings.NewReader(doc), fhir.Options{}); err == nil {
			t.Errorf("plain ID accepted identifier-shaped value %q", p.ID)
		}
	}
}

// P1: AllowOnly keeps the caller's slice, so a policy can be widened after it is made.
// (fhir's policy table is package-private, so only ingest code can do this today.)
func TestFindingP1_AllowOnlyAliasesCallerSlice(t *testing.T) {
	sinks := []phi.Sink{phi.SinkClinicianUI}
	pol := phi.AllowOnly(sinks...)
	sinks[0] = phi.SinkLog
	if pol(phi.SinkLog) {
		t.Errorf("policy built for clinician-ui now admits log after the caller edited its slice")
	}
}

// P2 (info): nothing the FHIR adapter returns can be persisted or served. Fail closed, by design.
func TestHeldP2_FHIRFieldsHaveNoDBOrAPIGrant(t *testing.T) {
	p, err := fhir.Read(strings.NewReader(`{"resourceType":"Patient","id":"p1","name":[{"family":"Quux"}],"birthDate":"1980-01-01"}`), fhir.Options{})
	if err != nil {
		t.Fatal(err)
	}
	f := &fdb{}
	db := sinklib.OnDB(f.open())
	var den *sinklib.DeniedError
	_, err = db.Exec(context.Background(), "INSERT", sinklib.ArgPHI(p.Names[0].Family))
	if !errors.As(err, &den) || len(f.stored) != 0 {
		t.Errorf("expected denial, got %v stored=%v", err, f.stored)
	}
	rec := httptest.NewRecorder()
	wh, _ := sinklib.WriteJSON(rec, 200, sinklib.JSONPHI("bd", p.BirthDate))
	if wh.Err() == nil || strings.Contains(rec.Body.String(), "1980") {
		t.Errorf("birthDate reached the API response: %s", rec.Body.String())
	}
	for _, s := range []phi.Sink{phi.SinkLog, phi.SinkAnalytics, phi.SinkAPIResponse, phi.SinkDatabase} {
		if phi.Admits(p.Names[0].Family, s) || phi.Admits(p.BirthDate, s) {
			t.Errorf("admitted for %s", s)
		}
	}
	var zero phi.Sensitive[string]
	if phi.Concretize(zero, phi.SinkClinicianUI) != "" || phi.Admits(zero, phi.SinkClinicianUI) {
		t.Error("zero value not fail-closed")
	}
}

// ---- things that held up -------------------------------------------------------------

func TestHeldHTMLAndJSONEscaping(t *testing.T) {
	evil := []string{`</title><script>alert(1)</script>`, `"><img src=x onerror=alert(1)>`, "a\x00b", "bad\xffutf8", "\u2028\u2029", `'; DROP TABLE x;--`, "a\r\nSet-Cookie: x=1"}
	for _, e := range evil {
		rec := httptest.NewRecorder()
		_, err := sinklib.WriteHTML(rec, 200, e, sinklib.HTMLHeading(e), sinklib.HTMLText(e), sinklib.HTMLRow(e, e),
			sinklib.HTMLPHIRow(e, phi.New(e, "d", phi.AllowOnly(phi.SinkAPIResponse))))
		if err != nil {
			t.Fatal(err)
		}
		b := rec.Body.String()
		base := httptest.NewRecorder()
		_, _ = sinklib.WriteHTML(base, 200, "x", sinklib.HTMLHeading("x"), sinklib.HTMLText("x"), sinklib.HTMLRow("x", "x"),
			sinklib.HTMLPHIRow("x", phi.New("x", "d", phi.AllowOnly(phi.SinkAPIResponse))))
		if strings.Count(b, "<") != strings.Count(base.Body.String(), "<") || strings.Count(b, ">") != strings.Count(base.Body.String(), ">") {
			t.Errorf("markup count differs for %q", e)
		}
		for _, bad := range []string{"<script", "<img"} {
			if strings.Contains(b, bad) {
				t.Errorf("unescaped %q in %q", bad, b)
			}
		}
		for k, v := range rec.Header() {
			for _, s := range v {
				if strings.ContainsAny(s, "\r\n") {
					t.Errorf("header %s has CR/LF", k)
				}
			}
		}
		if rec.Header().Get("Set-Cookie") != "" {
			t.Error("header injection")
		}
		rec = httptest.NewRecorder()
		_, err = sinklib.WriteJSON(rec, 200, sinklib.JSONStr(e, e), sinklib.JSONObj("o", sinklib.JSONStr(e+"1", e)))
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(rec.Body.String(), "<>&\u2028\u2029\x00") {
			t.Errorf("JSON body has raw dangerous char: %q", rec.Body.String())
		}
	}
}

func TestHeldDBErrorsAreWithheld(t *testing.T) {
	f := &fdb{execErr: func(a []string) error { return fmt.Errorf("dup key %v: %w", a, context.Canceled) }}
	db := sinklib.OnDB(f.open())
	arg := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkDatabase))
	_, err := db.Exec(context.Background(), "INSERT", sinklib.ArgPHI(arg))
	if err == nil || strings.Contains(err.Error(), secret) || strings.Contains(fmt.Sprintf("%+v %#v", err, err), secret) {
		t.Errorf("exec error: %v", err)
	}
	if !errors.Is(err, context.Canceled) {
		t.Error("sentinel lost")
	}
	// sqlrow read-side scan error (int conversion quotes the value in database/sql)
	f2 := &fdb{stored: []string{secret}}
	rows, _ := sqlrow.Query(context.Background(), sinklib.OnDB(f2.open()), "SELECT")
	rows.Next()
	var n int64
	err = rows.Scan(sqlrow.Int(&n))
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("scan error: %v", err)
	}
}

func TestHeldDenialWritesNothingAndZeroArgFails(t *testing.T) {
	f := &fdb{}
	db := sinklib.OnDB(f.open())
	ok := phi.New("x", "d", phi.AllowOnly(phi.SinkDatabase))
	no := phi.New(secret, "d", phi.AllowOnly(phi.SinkLog, phi.SinkClinicianUI, phi.SinkAPIResponse, phi.SinkAnalytics))
	if _, err := db.Exec(context.Background(), "I", sinklib.ArgPHI(ok), sinklib.ArgPHI(no)); err == nil || len(f.stored) != 0 {
		t.Error("partial write or no denial")
	}
	if _, err := db.Exec(context.Background(), "I", sinklib.Arg{}); err == nil {
		t.Error("zero Arg accepted")
	}
	var zdb sinklib.DB
	if _, err := zdb.Exec(context.Background(), "I"); err == nil {
		t.Error("zero DB accepted")
	}
}

func TestHeldRedactionUnderFmtAndJSON(t *testing.T) {
	arg := sinklib.ArgPHI(phi.New(secret, "d", phi.AllowOnly(phi.SinkDatabase)))
	jf := sinklib.JSONPHI("k", phi.New(secret, "d", phi.AllowOnly(phi.SinkAPIResponse)))
	type wrap struct {
		A sinklib.Arg
		J []sinklib.JSONField
	}
	for _, v := range []any{arg, jf, []sinklib.Arg{arg}, map[string]sinklib.Arg{"k": arg}, &arg, wrap{arg, []sinklib.JSONField{jf}}} {
		for _, f := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			if s := fmt.Sprintf(f, v); strings.Contains(s, secret) || strings.Contains(s, "5a65") {
				t.Errorf("%s of %T leaks: %s", f, v, s)
			}
		}
	}
}

func TestHeldBadStatusAndLimits(t *testing.T) {
	for _, st := range []int{100, 101, 204, 205, 301, 302, 399, 0, 600, -1} {
		rec := httptest.NewRecorder()
		_, err := sinklib.WriteJSON(rec, st, sinklib.JSONPHI("n", phi.New(secret, "d", phi.AllowOnly(phi.SinkAPIResponse))))
		if err == nil || strings.Contains(rec.Body.String(), secret) {
			t.Errorf("status %d", st)
		}
	}
}

func TestHeldFHIRErrorsAndPolicy(t *testing.T) {
	bad := []string{
		`{"resourceType":"Patient","id":"p","name":[{"family":"` + secret + `","bogus":1}]}`,
		`{"resourceType":"Patient","id":"` + secret + `"}`,
		`{"resourceType":"Patient","id":"p","birthDate":"` + secret + `"}`,
		`{"resourceType":"Patient","id":"p","` + secret + `":1}`,
		`{"resourceType":"Patient","id":"p","name":[{"use":"` + secret + `"}]}`,
		`{"resourceType":"Patient","id":"p","telecom":[{"value":"` + secret + `","system":"x"}]}`,
		`{"resourceType":"Patient","id":"p","id":"` + secret + `"}`,
	}
	for _, b := range bad {
		_, err := fhir.Read(strings.NewReader(b), fhir.Options{})
		if err == nil || strings.Contains(err.Error(), "Quux") || strings.Contains(err.Error(), "Zebediah") {
			t.Errorf("err=%v for %.60s", err, b)
		}
	}
	// copies and re-assignment keep the policy
	p, err := fhir.Read(strings.NewReader(`{"resourceType":"Patient","id":"p","name":[{"family":"Quux"}],"telecom":[{"value":"555"}]}`), fhir.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := p
	c.Names[0].Family = p.Telecom[0].Value
	if phi.Admits(c.Names[0].Family, phi.SinkLog) {
		t.Error("swap widened policy")
	}
	if got := fmt.Sprintf("%v %+v %#v", p, p, p); strings.Contains(got, "Quux") {
		t.Errorf("fmt of Patient leaks: %s", got)
	}
}

var _ = errors.New
