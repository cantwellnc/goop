package sinklib

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

// All data is synthetic.
func admitted(v string) phi.Sensitive[string] {
	return phi.New(v, "[withheld]", phi.AllowOnly(phi.SinkAPIResponse))
}
func clinicianOnly(v string) phi.Sensitive[string] {
	return phi.New(v, "[withheld]", phi.AllowOnly(phi.SinkClinicianUI, phi.SinkLog))
}

func TestJSONAdmittedAndWithheld(t *testing.T) {
	rec := httptest.NewRecorder()
	wh, err := WriteJSON(rec, 200,
		JSONStr("ward", "4W"),
		JSONPHI("name", admitted("Jane Synthetic")),
		JSONPHI("mrn", clinicianOnly("MRN-0000042")),
		JSONPHIInt("age", phi.New[int64](41, 0, phi.AllowOnly(phi.SinkAPIResponse))),
		JSONPHIInt("zip", phi.New[int64](90210, 0, phi.AllowOnly(phi.SinkLog))),
		JSONObj("visit", JSONBool("open", true), JSONPHI("note", clinicianOnly("synthetic note"))),
		JSONArr("alerts", JSONItem(JSONPHI("text", admitted("ok"))), JSONItem(JSONPHI("text", clinicianOnly("hidden")))),
	)
	if err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	want := `{"ward":"4W","name":"Jane Synthetic","mrn":"[withheld]","age":41,"zip":0,"visit":{"open":true,"note":"[withheld]"},"alerts":[{"text":"ok"},{"text":"[withheld]"}]}`
	if body != want {
		t.Errorf("body\n got %s\nwant %s", body, want)
	}
	for _, leak := range []string{"MRN-0000042", "synthetic note", "90210", "hidden"} {
		if strings.Contains(body, leak) {
			t.Errorf("body leaks %q", leak)
		}
	}
	if got := strings.Join(wh, ","); got != "mrn,zip,visit.note,alerts[1].text" {
		t.Errorf("withheld = %q", got)
	}
	var e *WithheldError
	if !errors.As(wh.Err(), &e) || strings.Contains(wh.Err().Error(), "MRN-0000042") {
		t.Errorf("Err() = %v", wh.Err())
	}
	if !json.Valid([]byte(body)) {
		t.Error("invalid JSON")
	}
}

func TestJSONNothingWithheldGivesNilErr(t *testing.T) {
	wh, err := WriteJSON(httptest.NewRecorder(), 200, JSONPHI("n", admitted("x")))
	if err != nil || wh.Err() != nil || len(wh) != 0 {
		t.Errorf("wh=%v err=%v", wh, err)
	}
}

func TestZeroSensitiveFailsClosed(t *testing.T) {
	rec := httptest.NewRecorder()
	wh, _ := WriteJSON(rec, 200, JSONPHI("n", phi.Sensitive[string]{}))
	if rec.Body.String() != `{"n":""}` || len(wh) != 1 {
		t.Errorf("%s %v", rec.Body.String(), wh)
	}
}

var hostile = []string{
	`"}, "admin": true, {"x":"`,
	"line1\nline2\r\n\ttab",
	`</script><script>alert(1)</script>`,
	`<img src=x onerror=alert(1)>`,
	"quote\" backslash\\ amp&    \x00 \xff\xfe",
	`" \"`,
}

func TestJSONValueCannotBreakOut(t *testing.T) {
	for _, h := range hostile {
		rec := httptest.NewRecorder()
		if _, err := WriteJSON(rec, 200, JSONStr("plain", h), JSONPHI("phi", admitted(h)), JSONStr("after", "ok")); err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("%q: invalid JSON: %v\n%s", h, err, rec.Body)
		}
		if len(m) != 3 || m["after"] != "ok" || m["admin"] != nil {
			t.Errorf("%q: structure changed: %v", h, m)
		}
		if strings.ContainsAny(rec.Body.String(), "<>") || strings.Contains(rec.Body.String(), " ") {
			t.Errorf("%q: raw angle bracket or separator in body: %s", h, rec.Body)
		}
	}
}

func TestJSONKeysAreEscaped(t *testing.T) {
	k := `a":"x","admin":"true`
	rec := httptest.NewRecorder()
	if _, err := WriteJSON(rec, 200, JSONStr(k, "v")); err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil || len(m) != 1 || m[k] != "v" {
		t.Errorf("%v %v", m, err)
	}
}

func TestJSONErrorsCarryNoValues(t *testing.T) {
	const secret = "Jane Synthetic"
	cases := map[string][]JSONField{
		"dup":   {JSONPHI("n", admitted(secret)), JSONStr("n", secret)},
		"empty": {JSONPHI("", admitted(secret))},
		"deep":  {deep(admitted(secret), maxDepth+3)},
		"large": {JSONStr("big", strings.Repeat("a", maxBody+1))},
	}
	for name, fs := range cases {
		rec := httptest.NewRecorder()
		wh, err := WriteJSON(rec, 200, fs...)
		if err == nil {
			t.Errorf("%s: want error", name)
			continue
		}
		all := err.Error() + rec.Body.String() + fmt.Sprint(wh) + fmt.Sprintf("%v %+v %#v", fs, fs, fs)
		if strings.Contains(all, secret) || strings.Contains(all, "aaaa") {
			t.Errorf("%s: value in error/response/fmt output: %s", name, all)
		}
		if rec.Code != 500 || rec.Body.String() != `{"error":"internal"}` {
			t.Errorf("%s: want fixed 500, got %d %q", name, rec.Code, rec.Body)
		}
	}
}

func deep(s phi.Sensitive[string], n int) JSONField {
	f := JSONPHI("leaf", s)
	for i := 0; i < n; i++ {
		f = JSONObj("o", f)
	}
	return f
}

func TestStatusRules(t *testing.T) {
	for _, code := range []int{0, 100, 204, 205, 301, 304, 399, 600} {
		rec := httptest.NewRecorder()
		if _, err := WriteJSON(rec, code, JSONPHI("n", admitted("Jane"))); !errors.Is(err, ErrBadStatus) {
			t.Errorf("%d: %v", code, err)
		}
		if strings.Contains(rec.Body.String(), "Jane") {
			t.Errorf("%d: leaked", code)
		}
	}
	rec := httptest.NewRecorder()
	if _, err := WriteJSON(rec, 404, JSONStr("e", "nf")); err != nil || rec.Code != 404 {
		t.Errorf("%d %v", rec.Code, err)
	}
}

func TestHeadersOverrideInherited(t *testing.T) {
	for name, write := range map[string]func(http.ResponseWriter){
		"json": func(w http.ResponseWriter) { WriteJSON(w, 200, JSONStr("a", "b")) },
		"html": func(w http.ResponseWriter) { WriteHTML(w, 200, "t", HTMLText("x")) },
	} {
		rec := httptest.NewRecorder()
		h := rec.Header()
		h.Set("Cache-Control", "public, max-age=3600")
		h.Set("ETag", `"abc"`)
		h.Set("Content-Type", "text/plain")
		h.Set("Content-Encoding", "gzip")
		write(rec)
		got := rec.Result().Header
		if got.Get("Cache-Control") != "no-store" || got.Get("ETag") != "" || got.Get("Content-Encoding") != "" ||
			got.Get("X-Content-Type-Options") != "nosniff" || got.Get("Content-Length") != fmt.Sprint(rec.Body.Len()) ||
			!strings.HasSuffix(got.Get("Content-Type"), "charset=utf-8") || !strings.Contains(got.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: headers %v", name, got)
		}
	}
}

func TestHTMLEscapesAndWithholds(t *testing.T) {
	for _, h := range hostile {
		rec := httptest.NewRecorder()
		wh, err := WriteHTML(rec, 200, h, HTMLHeading(h), HTMLText(h), HTMLRow(h, h),
			HTMLPHIRow("name", admitted(h)), HTMLPHIText(admitted(h)),
			HTMLPHIRow("mrn", clinicianOnly("MRN-0000042")))
		if err != nil {
			t.Fatal(err)
		}
		body := rec.Body.String()
		// Count markup characters: only the fixed template may contain < or >.
		skeleton := strings.Count(body, "<")
		fixed := httptest.NewRecorder()
		WriteHTML(fixed, 200, "t", HTMLHeading("h"), HTMLText("x"), HTMLRow("l", "v"), HTMLPHIRow("name", admitted("v")), HTMLPHIText(admitted("v")), HTMLPHIRow("mrn", clinicianOnly("v")))
		if skeleton != strings.Count(fixed.Body.String(), "<") {
			t.Errorf("%q: markup count changed (injection): %s", h, body)
		}
		if strings.Contains(body, "MRN-0000042") || strings.Join(wh, ",") != "mrn" {
			t.Errorf("withheld handling: %v", wh)
		}
		if strings.ContainsAny(strings.ReplaceAll(body, "\x00", ""), "\x00") || strings.Contains(body, "\xff") {
			t.Errorf("raw invalid bytes")
		}
	}
}

func TestHTMLScriptInjection(t *testing.T) {
	rec := httptest.NewRecorder()
	WriteHTML(rec, 200, "Chart", HTMLPHIRow("name", admitted(`<script>alert('x')</script>`)))
	b := rec.Body.String()
	if strings.Contains(b, "<script") || !strings.Contains(b, "&lt;script&gt;alert(&#39;x&#39;)&lt;/script&gt;") {
		t.Errorf("not escaped: %s", b)
	}
}

func TestHTMLDefaultsAndUnnamedWithheld(t *testing.T) {
	rec := httptest.NewRecorder()
	wh, _ := WriteHTML(rec, 200, "t", HTMLText("ok"), HTMLPHIText(clinicianOnly("secret value")))
	if strings.Contains(rec.Body.String(), "secret value") || !strings.Contains(rec.Body.String(), "[withheld]") || strings.Join(wh, ",") != "item[1]" {
		t.Errorf("%s %v", rec.Body, wh)
	}
}

func TestHTMLBadStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	if _, err := WriteHTML(rec, 302, "t", HTMLPHIText(admitted("Jane"))); !errors.Is(err, ErrBadStatus) || strings.Contains(rec.Body.String(), "Jane") {
		t.Errorf("%v %s", err, rec.Body)
	}
}

// Adversarial: every way a caller can print the field values it holds must show no data.
func TestFieldsRedactUnderFmtAndJSON(t *testing.T) {
	f := JSONPHI("n", admitted("Jane Synthetic"))
	h := HTMLPHIText(admitted("Jane Synthetic"))
	b, _ := json.Marshal(struct {
		F JSONField
		H HTMLItem
	}{f, h})
	s := fmt.Sprintf("%v %+v %#v %s %v %v", f, f, f, f, h, string(b))
	if strings.Contains(s, "Jane") || strings.Contains(s, "withheld") {
		t.Errorf("leak: %s", s)
	}
	s = fmt.Sprintf("%v %+v", []JSONField{f}, map[string]HTMLItem{"k": h})
	if strings.Contains(s, "Jane") {
		t.Errorf("leak in container: %s", s)
	}
}

type failWriter struct{ http.ResponseWriter }

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestWriteErrorIsWrappedWithoutBody(t *testing.T) {
	_, err := WriteJSON(failWriter{httptest.NewRecorder()}, 200, JSONPHI("n", admitted("Jane Synthetic")))
	if err == nil || strings.Contains(err.Error(), "Jane") {
		t.Errorf("%v", err)
	}
}
