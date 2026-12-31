package fhir

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// All data is synthetic. The values are chosen so that no 4-character piece of
// them occurs in this package's fixed error vocabulary.
const (
	secFamily = "Zxqvy"
	secGiven  = "Quimbleton"
	secMRN    = "MRN-7731905"
	secPhone  = "555-0100-ZQ"
	secStreet = "9 Wuthervane Zzyx Lane"
	secCity   = "Gryphonsford"
	secDOB    = "1987-03-09"
)

const goodDoc = `{
  "resourceType": "Patient",
  "id": "pat-001",
  "ward": "4W",
  "name": [{"use": "official", "family": "Zxqvy", "text": "Zxqvy Quimbleton Orrin", "given": ["Quimbleton", "Orrin"]}],
  "identifier": [
    {"use": "usual", "type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}]}, "system": "urn:example:mrn", "value": "MRN-7731905"},
    {"value": "OTHER-4401"}
  ],
  "birthDate": "1987-03-09",
  "telecom": [{"system": "phone", "use": "mobile", "value": "555-0100-ZQ"}],
  "address": [{"use": "home", "line": ["9 Wuthervane Zzyx Lane"], "city": "Gryphonsford", "state": "ZZ", "postalCode": "00000", "country": "Zzyxland"}]
}`

func mustRead(t *testing.T, s string) Patient {
	t.Helper()
	p, err := Read(strings.NewReader(s), Options{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return p
}

func TestReadGood(t *testing.T) {
	p := mustRead(t, goodDoc)
	if p.ID != "pat-001" || p.Ward != "4W" {
		t.Fatalf("plain fields: %q %q", p.ID, p.Ward)
	}
	if len(p.Names) != 1 || len(p.Names[0].Given) != 2 || len(p.Identifiers) != 2 || len(p.Telecom) != 1 || len(p.Addresses) != 1 {
		t.Fatal("shape")
	}
	if _, ok := p.MRN(); !ok {
		t.Fatal("no MRN")
	}
	if p.Identifiers[1].Kind != KindOther {
		t.Fatal("second identifier should be other")
	}
}

// recorder is the process's one clinician destination (registration is one-shot).
type recorder struct{ got []string }

func (r *recorder) Show(label, value string) error {
	r.got = append(r.got, label+"="+value)
	return nil
}

var clinician = &recorder{}

func TestMain(m *testing.M) {
	if err := sinklib.SetClinicianUI(clinician); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// shownToClinician returns what the clinician sink received while f ran.
func shownToClinician(f func()) string {
	clinician.got = nil
	f()
	return strings.Join(clinician.got, "\n")
}

func capture(t *testing.T, f func()) string {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	f()
	w.Close()
	os.Stdout = old
	b, _ := io.ReadAll(r)
	return string(b)
}

// phiFields lists every Sensitive in a Patient so the policy tests cannot
// forget a field. TestPhiFieldsComplete guards the list itself.
func phiFields(p Patient) map[string]phi.Sensitive[string] {
	m := map[string]phi.Sensitive[string]{"birthDate": p.BirthDate}
	for i, n := range p.Names {
		m[fmt.Sprintf("name[%d].family", i)] = n.Family
		m[fmt.Sprintf("name[%d].text", i)] = n.Text
		for j, g := range n.Given {
			m[fmt.Sprintf("name[%d].given[%d]", i, j)] = g
		}
	}
	for i, id := range p.Identifiers {
		m[fmt.Sprintf("identifier[%d]", i)] = id.Value
	}
	for i, c := range p.Telecom {
		m[fmt.Sprintf("telecom[%d]", i)] = c.Value
	}
	for i, a := range p.Addresses {
		for j, l := range a.Line {
			m[fmt.Sprintf("address[%d].line[%d]", i, j)] = l
		}
		m[fmt.Sprintf("address[%d].city", i)] = a.City
		m[fmt.Sprintf("address[%d].state", i)] = a.State
		m[fmt.Sprintf("address[%d].postalCode", i)] = a.PostalCode
		m[fmt.Sprintf("address[%d].country", i)] = a.Country
	}
	return m
}

func TestPolicyAllFieldsClinicianOnly(t *testing.T) {
	p := mustRead(t, goodDoc)
	fields := phiFields(p)
	if len(fields) != 13 {
		t.Fatalf("expected 13 populated PHI fields in the fixture, got %d", len(fields))
	}
	for name, s := range fields {
		logged := capture(t, func() { sinklib.Log("x", sinklib.PHI("v", s)) })
		if !strings.Contains(logged, `v="[withheld]"`) {
			t.Errorf("%s: log sink should get the default, got %s", name, logged)
		}
		shown := shownToClinician(func() { sinklib.Clinician("v", s) })
		if strings.Contains(shown, "[withheld]") || strings.TrimPrefix(shown, "v=") == "" {
			t.Errorf("%s: clinician sink should get the real value, got %q", name, shown)
		}
	}
}

func TestZeroPatientFailsClosed(t *testing.T) {
	var p Patient
	out := shownToClinician(func() { sinklib.Clinician("v", p.BirthDate) })
	if !strings.Contains(out, "[withheld]") && out != "v=" {
		t.Fatalf("zero value should not reveal anything: %q", out)
	}
}

// ---- errors never echo input ----

func substrings(s string, n int) []string {
	var out []string
	for i := 0; i+n <= len(s); i++ {
		out = append(out, s[i:i+n])
	}
	return out
}

var secrets = []string{secFamily, secGiven, secMRN, secPhone, secStreet, secCity, secDOB, "1987-13-45", "7731905", "Zzyxland"}

func assertNoEcho(t *testing.T, label string, err error, extra ...string) {
	t.Helper()
	var fe *Error
	if !errors.As(err, &fe) {
		t.Errorf("%s: error is %T, want *Error", label, err)
		return
	}
	if errors.Unwrap(err) != nil {
		t.Errorf("%s: error wraps another error", label)
	}
	msg := err.Error()
	if fe.Reason == ReasonInternal {
		t.Errorf("%s: internal error (a panic was recovered)", label)
	}
	if sub := echoed(msg, extra...); sub != "" {
		t.Errorf("%s: error %q contains input fragment %q", label, msg, sub)
	}
}

// echoed returns a 4-byte piece of any secret that appears in msg, or "".
func echoed(msg string, extra ...string) string {
	for _, s := range append(append([]string{}, secrets...), extra...) {
		for _, sub := range substrings(s, 4) {
			if strings.Contains(msg, sub) {
				return sub
			}
		}
	}
	return ""
}

type errReader struct{ err error }

func (e errReader) Read([]byte) (int, error) { return 0, e.err }

func TestErrorsNeverEchoInput(t *testing.T) {
	hdr := `{"resourceType":"Patient","id":"p1",`
	cases := map[string]string{
		"unknown key is a name":       hdr + `"Quimbleton":1}`,
		"unknown nested key":          hdr + `"name":[{"Zxqvy":"a"}]}`,
		"unknown key MRN":             hdr + `"identifier":[{"MRN-7731905":"a","value":"x"}]}`,
		"case differs":                hdr + `"Name":[]}`,
		"duplicate top key":           hdr + `"name":[],"name":[]}`,
		"duplicate key named secret":  `{"Zxqvy":1,"Zxqvy":2}`,
		"duplicate via escape":        hdr + `"name":[],"name":[]}`,
		"family is number":            hdr + `"name":[{"family":7731905}]}`,
		"family is object":            hdr + `"name":[{"family":{"Quimbleton":"Zxqvy"}}]}`,
		"name not array":              hdr + `"name":"Zxqvy Quimbleton"}`,
		"bad month":                   hdr + `"birthDate":"1987-13-45"}`,
		"bad date text":               hdr + `"birthDate":"Zxqvy"}`,
		"date wrong shape":            hdr + `"birthDate":"09/03/1987"}`,
		"date before 1800":            hdr + `"birthDate":"1799-01-01"}`,
		"date number":                 hdr + `"birthDate":19870309}`,
		"enum is a name":              hdr + `"name":[{"use":"Quimbleton"}]}`,
		"telecom system is a phone":   hdr + `"telecom":[{"system":"555-0100-ZQ","value":"x"}]}`,
		"id is a name":                `{"resourceType":"Patient","id":"Zxqvy Quimbleton"}`,
		"id is an MRN with slash":     `{"resourceType":"Patient","id":"MRN/7731905"}`,
		"id too long":                 `{"resourceType":"Patient","id":"` + strings.Repeat("Zxqvy", 20) + `"}`,
		"ward is a street":            hdr + `"ward":"9 Wuthervane Zzyx Lane!"}`,
		"resourceType is a name":      `{"resourceType":"Quimbleton","id":"p"}`,
		"resourceType number":         `{"resourceType":7731905,"id":"p"}`,
		"control char in name":        hdr + `"name":[{"family":"Zxqvy\u0000Quimbleton"}]}`,
		"newline in value":            hdr + `"name":[{"family":"Zxqvy\nQuimbleton"}]}`,
		"empty value":                 hdr + `"name":[{"family":""}]}`,
		"long value":                  hdr + `"name":[{"family":"` + strings.Repeat("Zxqvy", 100) + `"}]}`,
		"identifier without value":    hdr + `"identifier":[{"use":"usual","system":"Quimbleton"}]}`,
		"coding code number":          hdr + `"identifier":[{"value":"x","type":{"coding":[{"code":7731905}]}}]}`,
		"coding unknown key":          hdr + `"identifier":[{"value":"x","type":{"coding":[{"Zxqvy":"MR"}]}}]}`,
		"syntax: bare word":           hdr + `"name":Quimbleton}`,
		"syntax: unterminated string": hdr + `"name":[{"family":"Zxqvy`,
		"syntax: truncated key":       `{"resourceType":"Patient","Quimb`,
		"syntax: bad escape":          hdr + `"name":[{"family":"Zx\qvy"}]}`,
		"syntax: bad unicode escape":  hdr + `"name":[{"family":"\uZxqv"}]}`,
		"syntax: missing colon":       `{"resourceType" "Quimbleton"}`,
		"syntax: comma":               `{"resourceType":"Patient",,"Zxqvy":1}`,
		"syntax: single quotes":       `{'Zxqvy':'Quimbleton'}`,
		"syntax: non-string key":      `{7731905:1}`,
		"syntax: empty":               ``,
		"syntax: whitespace":          "  \n ",
		"syntax: invalid utf8":        hdr + "\"name\":[{\"family\":\"Zxqvy\xff\xfeQuimbleton\"}]}",
		"trailing data":               goodDoc + ` Quimbleton`,
		"two documents":               goodDoc + goodDoc,
		"top-level array":             `["Zxqvy"]`,
		"top-level string":            `"Zxqvy Quimbleton"`,
		"top-level null":              `null`,
		"top-level number":            `7731905`,
		"deep nesting":                hdr + `"name":` + strings.Repeat(`[`, 200) + `"Zxqvy"` + strings.Repeat(`]`, 200) + `}`,
		"deep nesting in unknown key": hdr + `"Quimbleton":` + strings.Repeat(`{"a":`, 200) + `1` + strings.Repeat(`}`, 200),
		"too many array items":        hdr + `"name":[` + strings.Repeat(`{},`, 40) + `{}]}`,
		"too many nodes":              hdr + `"Quimbleton":[` + strings.Repeat(`0,`, 5000) + `0]}`,
		"too large":                   hdr + `"name":[{"family":"` + strings.Repeat("Zxqvy", DefaultMaxBytes/5) + `"}]}`,
	}
	for name, in := range cases {
		_, err := Read(strings.NewReader(in), Options{})
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		assertNoEcho(t, name, err)
	}
}

func TestReaderErrorsAreDropped(t *testing.T) {
	for _, msg := range []string{"dial 10.0.0.7: Zxqvy MRN-7731905 reset", "Quimbleton"} {
		_, err := Read(errReader{errors.New(msg)}, Options{})
		assertNoEcho(t, "reader error", err, msg)
		var fe *Error
		if !errors.As(err, &fe) || fe.Reason != ReasonRead {
			t.Errorf("want ReasonRead, got %v", err)
		}
	}
	// A reader that fails after delivering part of a secret.
	r := io.MultiReader(strings.NewReader(`{"resourceType":"Patient","id":"p","name":[{"family":"Zxqvy`), errReader{errors.New("boom Quimbleton")})
	_, err := Read(r, Options{})
	assertNoEcho(t, "mid-stream reader error", err, "boom Quimbleton")
	if _, err := Read(nil, Options{}); err == nil {
		t.Error("nil reader accepted")
	}
}

func TestSizeLimit(t *testing.T) {
	pad := strings.Repeat(" ", 100)
	doc := `{"resourceType":"Patient","id":"p"}` + pad
	if _, err := Read(strings.NewReader(doc), Options{MaxBytes: 1000}); err != nil {
		t.Fatalf("under limit: %v", err)
	}
	_, err := Read(strings.NewReader(doc), Options{MaxBytes: 50})
	var fe *Error
	if !errors.As(err, &fe) || fe.Reason != ReasonTooLarge {
		t.Fatalf("over limit: %v", err)
	}
	// Exactly at the limit is allowed; one more byte is not.
	exact := `{"resourceType":"Patient","id":"p"}`
	if _, err := Read(strings.NewReader(exact), Options{MaxBytes: len(exact)}); err != nil {
		t.Errorf("exact limit: %v", err)
	}
	if _, err := Read(strings.NewReader(exact+" "), Options{MaxBytes: len(exact)}); err == nil {
		t.Error("one byte over the limit accepted")
	}
	// The reader is not consumed past the limit by more than one buffer read.
	big := &countingReader{r: strings.NewReader(strings.Repeat("a", 10<<20))}
	if _, err := Read(big, Options{MaxBytes: 1024}); err == nil {
		t.Error("accepted")
	}
	if big.n > 1025 {
		t.Errorf("read %d bytes past a 1024 limit", big.n)
	}
	if (Options{MaxBytes: 1 << 40}).limit() != maxHardBytes {
		t.Error("limit not clamped")
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

func TestFromRequest(t *testing.T) {
	post := func(ct, body string) (*httptest.ResponseRecorder, *http.Request) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		if ct != "" {
			r.Header.Set("Content-Type", ct)
		}
		return httptest.NewRecorder(), r
	}
	for _, ct := range []string{"application/fhir+json", "application/json; charset=utf-8"} {
		w, r := post(ct, goodDoc)
		if _, err := FromRequest(w, r, Options{}); err != nil {
			t.Errorf("%s: %v", ct, err)
		}
	}
	for _, ct := range []string{"", "text/plain", "application/Quimbleton", "application/json; Zxqvy", "\x00"} {
		w, r := post(ct, goodDoc)
		_, err := FromRequest(w, r, Options{})
		if err == nil {
			t.Errorf("content type %q accepted", ct)
			continue
		}
		assertNoEcho(t, "content-type", err, ct)
	}
	w, r := post("application/json", strings.Repeat("a", 5000))
	if _, err := FromRequest(w, r, Options{MaxBytes: 100}); err == nil {
		t.Error("oversized body accepted")
	} else if fe := err.(*Error); fe.Reason != ReasonTooLarge {
		t.Errorf("oversized body: reason %q", fe.Reason)
	} else {
		assertNoEcho(t, "oversize", err)
	}
	// nil recorder, empty and nil bodies.
	_, r = post("application/json", goodDoc)
	if _, err := FromRequest(nil, r, Options{}); err != nil {
		t.Error(err)
	}
	r = httptest.NewRequest("POST", "/", nil)
	r.Header.Set("Content-Type", "application/json")
	if _, err := FromRequest(nil, r, Options{}); err == nil {
		t.Error("empty body accepted")
	}
	if _, err := FromRequest(nil, nil, Options{}); err == nil {
		t.Error("nil request accepted")
	}
}

// Plain-typed fields cannot carry free text: whatever passes is from a fixed
// list or a restricted character set.
func TestPlainFieldsAreRestricted(t *testing.T) {
	for _, id := range []string{"a b", "a/b", "a_b", "é", "a\n", strings.Repeat("a", 65), ""} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":%q}`, id)
		if _, err := Read(strings.NewReader(doc), Options{}); err == nil {
			t.Errorf("id %q accepted", id)
		}
	}
	for _, w := range []string{"4W", "ICU-2", "W3.1"} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":"p","ward":%q}`, w)
		if _, err := Read(strings.NewReader(doc), Options{}); err != nil {
			t.Errorf("ward %q rejected: %v", w, err)
		}
	}
	// No space (audit F1: "Jane Doe" used to fit), no underscore, at most 16.
	for _, w := range []string{"Jane Doe", "Ward 3.1", "a_b", strings.Repeat("a", 17), ""} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":"p","ward":%q}`, w)
		if _, err := Read(strings.NewReader(doc), Options{}); err == nil {
			t.Errorf("ward %q accepted", w)
		}
	}
}

// Known limit: a free-text name that happens to fit the id or ward character set
// is accepted into a plain field. The package checks shape, not meaning.
func TestKnownLimitShapeNotMeaning(t *testing.T) {
	p := mustRead(t, `{"resourceType":"Patient","id":"MRN-7731905","ward":"Zxqvy"}`)
	if p.ID != "MRN-7731905" || p.Ward != "Zxqvy" {
		t.Fatal("expected acceptance; if this changes, update docs/12-fhir-ingestion.md")
	}
}

func TestBirthDateForms(t *testing.T) {
	for _, d := range []string{"1987", "1987-03", "1987-03-09", "2000-02-29"} {
		mustRead(t, fmt.Sprintf(`{"resourceType":"Patient","id":"p","birthDate":%q}`, d))
	}
	for _, d := range []string{"1987-3-9", "1987-02-30", "2001-02-29", "1987-03-09T00:00:00Z", "19870309", " 1987", "0000", "-123", "+1987", "1987-00-10"} {
		doc := fmt.Sprintf(`{"resourceType":"Patient","id":"p","birthDate":%q}`, d)
		if _, err := Read(strings.NewReader(doc), Options{}); err == nil {
			t.Errorf("date %q accepted", d)
		}
	}
}

func TestStrictness(t *testing.T) {
	for name, doc := range map[string]string{
		"missing id":          `{"resourceType":"Patient"}`,
		"missing resource":    `{"id":"p"}`,
		"wrong resource type": `{"resourceType":"Observation","id":"p"}`,
		"unknown top key":     `{"resourceType":"Patient","id":"p","gender":"x"}`,
		"unknown nested":      `{"resourceType":"Patient","id":"p","name":[{"prefix":["Dr"]}]}`,
		"null name":           `{"resourceType":"Patient","id":"p","name":null}`,
		"duplicate id":        `{"resourceType":"Patient","id":"p","id":"q"}`,
	} {
		if _, err := Read(strings.NewReader(doc), Options{}); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// ---- randomized: no panic, and every error has the fixed grammar ----

var (
	msgGrammar  = regexp.MustCompile(`^fhir: [a-zA-Z ]+( at (resourceType|id|ward|birthDate|(name|identifier|telecom|address)(\[[0-9]+\])?(\.(given|line|type|coding|use|family|text|value|system|code|display|city|state|postalCode|country)(\[[0-9]+\])?)*))?( \(offset [0-9]+\))?$`)
	knownReason = map[Reason]bool{ReasonRead: true, ReasonTooLarge: true, ReasonSyntax: true, ReasonTrailing: true, ReasonDepth: true, ReasonComplex: true, ReasonDuplicate: true, ReasonUnknown: true, ReasonType: true, ReasonValue: true, ReasonMissing: true, ReasonResource: true, ReasonContentType: true}
)

func checkOutcome(t *testing.T, in []byte) {
	t.Helper()
	p, err := Read(bytes.NewReader(in), Options{MaxBytes: 4096})
	if err == nil {
		_ = phiFields(p)
		return
	}
	var fe *Error
	if !errors.As(err, &fe) || !knownReason[fe.Reason] {
		t.Fatalf("bad error %T %v for %q", err, err, in)
	}
	if !msgGrammar.MatchString(err.Error()) {
		t.Fatalf("error %q is outside the fixed grammar (input %q)", err.Error(), in)
	}
	assertNoEcho(t, "random", err)
}

func TestRandomMutations(t *testing.T) {
	rng := rand.New(rand.NewSource(1)) // fixed seed: reproducible
	seeds := [][]byte{[]byte(goodDoc), []byte(`{"resourceType":"Patient","id":"p"}`)}
	frag := []string{`"`, `\`, `{`, `}`, `[`, `]`, `,`, `:`, `null`, `1e999`, `"\u0000"`, "\xff", `"Zxqvy"`, `"name"`, `"id"`, `-0`}
	for i := 0; i < 20000; i++ {
		b := append([]byte(nil), seeds[rng.Intn(len(seeds))]...)
		for k := rng.Intn(4) + 1; k > 0 && len(b) > 0; k-- {
			pos := rng.Intn(len(b))
			switch rng.Intn(4) {
			case 0:
				b[pos] = byte(rng.Intn(256))
			case 1:
				b = append(b[:pos], b[pos+1:]...)
			case 2:
				f := frag[rng.Intn(len(frag))]
				b = append(b[:pos], append([]byte(f), b[pos:]...)...)
			case 3:
				b = b[:pos]
			}
		}
		checkOutcome(t, b)
	}
}

func FuzzRead(f *testing.F) {
	f.Add([]byte(goodDoc))
	f.Add([]byte(`{"resourceType":"Patient","id":"p","name":[{"family":"Zxqvy"`))
	f.Fuzz(func(t *testing.T, in []byte) { checkOutcome(t, in) })
}

// Control: the echo check must fire on text that quotes input, such as what
// encoding/json produces, or the no-echo tests prove nothing.
func TestEchoCheckCatchesLeaks(t *testing.T) {
	for _, msg := range []string{`json: unknown field "Quimbleton"`, `parsing time "1987-13-45": month out of range`, "unexpected MRN-7731905"} {
		if echoed(msg) == "" {
			t.Errorf("%q not detected", msg)
		}
	}
}
