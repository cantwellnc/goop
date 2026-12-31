// Package audit_test holds the WP2 audit reproductions (REPORT.md). Each finding is
// either fixed, and its reproduction is now a passing regression test named
// TestFixed*, or a known limit, named TestKnownLimit* and skipped with the reason
// (remove the t.Skip to see the original failure). Tests named TestHeld* record
// attacks that did not work. All data is synthetic.
package audit_test

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/checker"
	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/ingest/sqlrow"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

const secret = "Zebediah Quux-Synthetic"

// W1 (fixed): a value stored with a clinician+database policy used to be read back
// through sqlrow with a caller-written policy and printed by the log sink. PHIString
// now takes a reviewed grant.Grant; even the widest (Served) does not admit the log.
func TestFixedW1_PolicyNotWidenedOnReadBack(t *testing.T) {
	f := &fdb{}
	db := sinklib.OnDB(f.open())
	ctx := context.Background()

	// Name as ingestion would mint it: clinician UI and database only. Never log.
	name := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI, phi.SinkDatabase))
	if _, err := db.Exec(ctx, "INSERT INTO t(name) VALUES (?)", sinklib.ArgPHI(name)); err != nil {
		t.Fatal(err)
	}

	// A func literal no longer compiles here; the caller can only name a reviewed grant.
	var got phi.Sensitive[string]
	rows, err := sqlrow.Query(ctx, db, "SELECT name FROM t")
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal("no row")
	}
	if err := rows.Scan(sqlrow.PHIString(&got, "[withheld]", grant.Served)); err != nil {
		t.Fatal(err)
	}

	out := captureStdout(t, func() { sinklib.Log("patient", sinklib.PHI("name", got)) })
	if strings.Contains(out, secret) {
		t.Errorf("log sink printed cleartext of a value whose original policy never admitted log: %s", out)
	}
}

// W1 (fixed, checker part): a caller-written phi.Policy is PHI005 outside ingest.
func TestFixedW1_CallerWrittenPolicyReported(t *testing.T) {
	wantCodes(t, "fixtures/policywiden", map[string]int{"PHI005": 8})
}

// A1 (fixed): assembly and body-less declarations are PHI004 outside trusted code.
// fixtures/asmpeek's own test shows the assembly does read the raw value.
func TestFixedA1_AssemblyReported(t *testing.T) {
	wantCodes(t, "fixtures/asmpeek", map[string]int{"PHI004": 2})
}

// W3 (fixed): QueryRows and Rows.Scan are PHI007 outside ingest and trusted packages.
// At run time a trusted caller can still scan a column into a string; that is what
// sqlrow is for. The checker is what keeps application code from doing it.
func TestFixedW3_QueryRowsReported(t *testing.T) {
	wantCodes(t, "fixtures/queryrows", map[string]int{"PHI007": 2})
}

// S1 (fixed) needs a module with a cmd/ library; its regression test is
// TestStartupOnlyFromMain in cmd/phicheck, and audit/startupshim.sh now prints exit 1 twice.

// wantCodes checks dir (relative to audit/) with the checker, from source, and
// compares the number of diagnostics per code.
func wantCodes(t *testing.T, dir string, want map[string]int) {
	t.Helper()
	ds, err := checker.CheckDir(token.NewFileSet(), dir, "github.com/cantwellnc/goop/audit/"+dir, "github.com/cantwellnc/goop")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, d := range ds {
		got[d.Category]++
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s: got %v, want %v", dir, got, want)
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

// W2 (fixed): sinklib.DB.QueryRows used to sanitise the query error but return the raw
// *sql.Rows, so an iteration error that quoted the bound PHI argument reached the
// caller. It now returns *sinklib.Rows, whose errors keep only sentinels.
func TestFixedW2_QueryRowsIterationErrorWithheld(t *testing.T) {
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
	err = rows.Err()
	if err == nil {
		t.Fatal("expected the driver's iteration error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("rows.Err() quotes the PHI argument: %q", err.Error())
	}
}

// W3: at run time QueryRows + plain Scan still returns PHI written with ArgPHI as a
// plain string: sinklib cannot know which columns are PHI. Kept to show what PHI007
// (TestFixedW3_QueryRowsReported) prevents application code from doing.
func TestW3_TrustedReadBackIsPlain(t *testing.T) {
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
	if s != secret {
		t.Errorf("expected the raw column through the trusted read path, got %q", s)
	}
}

// H1 (fixed for cache headers): CDN and shared-cache headers set by earlier
// middleware used to survive the response sink.
func TestFixedH1_InheritedCacheHeadersRemoved(t *testing.T) {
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
	for _, k := range []string{"Cdn-Cache-Control", "Surrogate-Control", "Expires"} {
		if v := rec.Header().Get(k); v != "" {
			t.Errorf("PHI response still carries %s: %q (Cache-Control is %q)", k, v, rec.Header().Get("Cache-Control"))
		}
	}
}

// H1 (known limit, CORS part): Access-Control-Allow-Origin set by middleware stays.
func TestKnownLimitH1_InheritedCORSHeader(t *testing.T) {
	t.Skip("KNOWN LIMIT: CORS is a deployment decision the sink cannot make; deleting it would break legitimate cross-origin API clients. ACAO: * also stops browsers sending credentials. See docs/11-http-sinks.md")
	rec := httptest.NewRecorder()
	rec.Header().Set("Access-Control-Allow-Origin", "*")
	if _, err := sinklib.WriteJSON(rec, 200, sinklib.JSONStr("a", "b")); err != nil {
		t.Fatal(err)
	}
	if v := rec.Header().Get("Access-Control-Allow-Origin"); v != "" {
		t.Errorf("PHI response still carries Access-Control-Allow-Origin: %q", v)
	}
}

type quotingWriter struct{ h http.Header }

func (w *quotingWriter) Header() http.Header { return w.h }
func (w *quotingWriter) WriteHeader(int)     {}
func (w *quotingWriter) Write(p []byte) (int, error) {
	return 0, fmt.Errorf("compress: failed to encode %q", p) // a wrapping middleware that quotes its input
}

// H2 (fixed): a write failure used to be wrapped with %w, so whatever the wrapping
// writer put in its error was returned. It is now sinklib.ErrWrite.
func TestFixedH2_WriteErrorWithheld(t *testing.T) {
	w := &quotingWriter{h: http.Header{}}
	p := phi.New(secret, "[withheld]", phi.AllowOnly(phi.SinkAPIResponse))
	_, err := sinklib.WriteJSON(w, 200, sinklib.JSONPHI("name", p))
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) || !errors.Is(err, sinklib.ErrWrite) {
		t.Errorf("error returned by WriteJSON contains the response body or is not ErrWrite: %q", err.Error())
	}
}

// H3 (known limit): a policy that answers differently on consecutive calls makes Withheld lie.
// The DB sink asks twice and refuses; the HTTP sinks ask once for Admits and again for Concretize.
func TestKnownLimitH3_FlappingPolicyWithheldIsWrong(t *testing.T) {
	t.Skip("KNOWN LIMIT: needs one call in trusted/phi that returns the value and the admitted bit together. Only ingest and trusted code can write a policy now (PHI005 on phi.Policy, W1), and the reviewed grants are pure")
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

// H4 (known limit): when a handler (or middleware) already wrote the header, the sink's
// security headers are silently not applied and no error says so.
func TestKnownLimitH4_HeadersAlreadyCommitted(t *testing.T) {
	t.Skip("KNOWN LIMIT: net/http gives no reliable way to tell that the header was committed. Do not call WriteHeader before a sinklib response sink; see docs/11-http-sinks.md")
	rec := httptest.NewRecorder()
	rec.WriteHeader(200) // an earlier layer committed the header
	if _, err := sinklib.WriteJSON(rec, 200, sinklib.JSONStr("a", "b")); err != nil {
		t.Fatal(err)
	}
	if got := rec.Result().Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("no-store not on the wire (Cache-Control=%q) and WriteJSON returned nil", got)
	}
}

// F1 (fixed): ward used to accept spaces and 32 characters, so a person's name fit a
// plain field. Ward is now letters, digits, '.', '-', 1 to 16.
func TestFixedF1_WardRejectsFreeTextName(t *testing.T) {
	p, err := fhir.Read(strings.NewReader(`{"resourceType":"Patient","id":"p1","ward":"Jane Doe"}`), fhir.Options{})
	if err == nil {
		t.Errorf("plain Ward accepted %q; plain fields reach logs unredacted", p.Ward)
	}
}

// F2 (known limit): id accepts SSN-shaped and date-shaped values and dotted names; id is
// the log correlation key.
func TestKnownLimitF2_IDAdmitsSSNAndDOBShapes(t *testing.T) {
	t.Skip("KNOWN LIMIT: the shape check cannot tell an MRN from an opaque id. The fix is to log a keyed pseudonym of ID instead of ID (a start-up key setter is being added to trusted/), not a stricter shape. See docs/12-fhir-ingestion.md")
	for _, id := range []string{"123-45-6789", "1980-01-01", "jane.q.doe", "5551234567"} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":%q}`, id)
		if p, err := fhir.Read(strings.NewReader(doc), fhir.Options{}); err == nil {
			t.Errorf("plain ID accepted identifier-shaped value %q", p.ID)
		}
	}
}

// P1 (fixed): AllowOnly used to keep the caller's slice, so a policy could be widened
// after it was made. It copies now.
func TestFixedP1_AllowOnlyCopiesCallerSlice(t *testing.T) {
	sinks := []phi.Sink{phi.SinkClinicianUI}
	pol := phi.AllowOnly(sinks...)
	sinks[0] = phi.SinkLog
	if pol(phi.SinkLog) {
		t.Errorf("policy built for clinician-ui now admits log after the caller edited its slice")
	}
}

// P2: by default (zero Options) nothing the FHIR adapter returns can be persisted or
// served. Fail closed, by design; TestFixedP2 shows the reviewed grants that can.
func TestHeldP2_FHIRDefaultHasNoDBOrAPIGrant(t *testing.T) {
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

// P2 (fixed): fhir.Options.Grant names a reviewed grant, so a service can store
// (grant.Stored) or serve (grant.Served) a record without writing a policy itself.
// No grant admits the log.
func TestFixedP2_FHIRReviewedGrants(t *testing.T) {
	doc := `{"resourceType":"Patient","id":"p1","name":[{"family":"Quux"}],"birthDate":"1980-01-01"}`
	for _, c := range []struct {
		g       grant.Grant
		db, api bool
	}{{grant.Stored, true, false}, {grant.Served, true, true}} {
		p, err := fhir.Read(strings.NewReader(doc), fhir.Options{Grant: c.g})
		if err != nil {
			t.Fatal(err)
		}
		f := &fdb{}
		_, err = sinklib.OnDB(f.open()).Exec(context.Background(), "INSERT", sinklib.ArgPHI(p.Names[0].Family))
		if (err == nil) != c.db || (len(f.stored) == 1) != c.db {
			t.Errorf("%s: database write err=%v stored=%d, want admitted=%v", c.g, err, len(f.stored), c.db)
		}
		rec := httptest.NewRecorder()
		wh, _ := sinklib.WriteJSON(rec, 200, sinklib.JSONPHI("bd", p.BirthDate))
		if (wh.Err() == nil) != c.api || strings.Contains(rec.Body.String(), "1980") != c.api {
			t.Errorf("%s: API response %s, want admitted=%v", c.g, rec.Body.String(), c.api)
		}
		if out := captureStdout(t, func() { sinklib.Log("p", sinklib.PHI("n", p.Names[0].Family)) }); strings.Contains(out, "Quux") {
			t.Errorf("%s: log sink printed the name: %s", c.g, out)
		}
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
