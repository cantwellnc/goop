package sinklib

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
)

func TestJSONValueShapes(t *testing.T) {
	cases := []struct {
		name     string
		v        JSONValue
		body     string
		withheld []string
	}{
		{"top-level array of objects",
			ValArr(ValObj(JSONStr("id", "j1"), JSONPHI("patient", admitted("Patient/1"))),
				ValObj(JSONStr("id", "j2"), JSONPHI("patient", clinicianOnly("Patient/2")))),
			`[{"id":"j1","patient":"Patient/1"},{"id":"j2","patient":"[withheld]"}]`,
			[]string{"[1].patient"}},
		{"array of strings under a key",
			ValObj(JSONVal("appointments", ValStrs("a1", "a2")), JSONVal("none", ValStrs())),
			`{"appointments":["a1","a2"],"none":[]}`, nil},
		{"mixed array of scalars and PHI",
			ValObj(JSONVal("xs", ValArr(ValInt(1), ValBool(false), ValPHI(admitted("ok")), ValPHI(clinicianOnly("no")), ValPHIInt(clinicianOnlyInt(7))))),
			`{"xs":[1,false,"ok","[withheld]",0]}`, []string{"xs[3]", "xs[4]"}},
		{"top-level string", ValStr("ok"), `"ok"`, nil},
		{"top-level PHI admitted", ValPHI(admitted("Jane")), `"Jane"`, nil},
		{"top-level PHI withheld", ValPHI(clinicianOnly("Jane")), `"[withheld]"`, []string{"$"}},
		{"top-level int", ValInt(-3), `-3`, nil},
		{"nested arrays", ValArr(ValArr(ValStr("a")), ValArr()), `[["a"],[]]`, nil},
		{"empty object", ValObj(), `{}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			wh, err := WriteJSONValue(rec, 200, c.v)
			if err != nil {
				t.Fatal(err)
			}
			if got := rec.Body.String(); got != c.body {
				t.Errorf("body %s, want %s", got, c.body)
			}
			if !json.Valid(rec.Body.Bytes()) {
				t.Error("invalid JSON")
			}
			if !reflect.DeepEqual([]string(wh), c.withheld) {
				t.Errorf("withheld %q, want %q", wh, c.withheld)
			}
			if rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Error("PHI response headers missing")
			}
		})
	}
}

// The same build errors as WriteJSON, anywhere in the tree, and nothing of the data is sent.
func TestJSONValueErrors(t *testing.T) {
	const secret = "Jane Synthetic"
	deepArr := ValPHI(admitted(secret))
	for i := 0; i < maxDepth+2; i++ {
		deepArr = ValArr(deepArr)
	}
	cases := map[string]struct {
		v    JSONValue
		want error
	}{
		"dup in array item": {ValArr(ValObj(JSONPHI("n", admitted(secret)), JSONStr("n", secret))), ErrDuplicateKey},
		"empty key":         {ValArr(ValObj(JSONPHI("", admitted(secret)))), ErrEmptyKey},
		"deep arrays":       {deepArr, ErrTooDeep},
		"large array":       {ValStrs(strings.Repeat("a", maxBody/2), strings.Repeat("a", maxBody/2), secret), ErrTooLarge},
	}
	for name, c := range cases {
		rec := httptest.NewRecorder()
		wh, err := WriteJSONValue(rec, 200, c.v)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: want %v, got %v", name, c.want, err)
		}
		if wh != nil || rec.Code != 500 || rec.Body.String() != `{"error":"internal"}` || strings.Contains(rec.Body.String(), secret) {
			t.Errorf("%s: sent %d %q", name, rec.Code, rec.Body)
		}
	}
	rec := httptest.NewRecorder()
	if _, err := WriteJSONValue(rec, 302, ValStr("x")); !errors.Is(err, ErrBadStatus) {
		t.Errorf("redirect: %v", err)
	}
}

func TestJSONValueRedactsUnderFmt(t *testing.T) {
	v := ValArr(ValPHI(admitted("Jane Synthetic")))
	for _, s := range []string{fmtS("%v", v), fmtS("%+v", []JSONValue{v}), fmtS("%#v", struct{ v JSONValue }{v}), fmtS("%s", struct{ v JSONValue }{v})} {
		if strings.Contains(s, "Jane") {
			t.Errorf("fmt printed PHI: %s", s)
		}
	}
	b, _ := json.Marshal(struct{ V JSONValue }{v})
	if strings.Contains(string(b), "Jane") {
		t.Errorf("json printed PHI: %s", b)
	}
}

func clinicianOnlyInt(v int64) phi.Sensitive[int64] {
	return phi.New(v, 0, phi.AllowOnly(phi.SinkClinicianUI))
}

func fmtS(format string, v any) string { return fmt.Sprintf(format, v) }
