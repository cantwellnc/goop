// Package fhir is the ingestion adapter for FHIR-style Patient JSON. It is the
// boundary where PHI becomes phi.Sensitive: a handler passes the request (or any
// io.Reader) in and gets back a Patient whose PHI fields are already wrapped with
// a policy chosen here, so the handler never holds the raw bytes or raw values.
//
// This is a trusted package (see CODEOWNERS and docs/12-fhir-ingestion.md). Three
// rules hold for every change to it:
//
//  1. phi.New is called in exactly one place, seal, with a reviewed grant
//     (ingest/grant) chosen through Options.Grant.
//  2. No error leaves the package unless it is an *Error built from constants.
//     Errors from encoding/json, time, mime or the reader are dropped, never
//     wrapped or formatted, because they quote the input.
//  3. Input values reach no plain-typed field except after a strict shape check
//     (enum, or a short restricted character set).
package fhir

import (
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/cantwellnc/goop/ingest/grant"
	"github.com/cantwellnc/goop/trusted/phi"
)

// Default limits.
const (
	DefaultMaxBytes = 256 << 10
	maxHardBytes    = 8 << 20
	maxString       = 256 // bytes, per PHI value
	maxItems        = 32  // per array
)

// Options tunes a read. The zero value is the default.
type Options struct {
	// MaxBytes bounds the input. Zero means DefaultMaxBytes. Values above
	// 8 MiB are clamped: a Patient resource has no business being larger.
	MaxBytes int

	// Grant is the reviewed policy (ingest/grant) every PHI field is sealed
	// under. Zero means grant.ClinicianOnly: shown to clinicians and nowhere else.
	// A service that keeps the record chooses grant.Stored, one that also returns
	// it from its API grant.Served. An unknown Grant fails the read
	// (ReasonOption). All fields share one grant, so swapping fields between
	// values of one Patient cannot widen anything.
	Grant grant.Grant
}

func (o Options) grant() (grant.Grant, bool) {
	if o.Grant == 0 {
		return grant.ClinicianOnly, true
	}
	return o.Grant, o.Grant.Valid()
}

func (o Options) limit() int {
	switch {
	case o.MaxBytes <= 0:
		return DefaultMaxBytes
	case o.MaxBytes > maxHardBytes:
		return maxHardBytes
	}
	return o.MaxBytes
}

// Patient is a decoded Patient resource. ID and Ward are plain strings that
// passed a restricted-charset check (see their docs). Every other string that
// came from the input is phi.Sensitive, except small enumerations (Use, System,
// Kind), which can only hold values from a fixed list in this package.
type Patient struct {
	ID          string // logical id; letters, digits, '-' and '.', 1 to 64 characters
	Ward        string // letters, digits, '.', '-', 1 to 16 characters: no space, so no "Jane Doe"
	Names       []HumanName
	Identifiers []Identifier
	BirthDate   phi.Sensitive[string] // YYYY, YYYY-MM or YYYY-MM-DD, validated
	Telecom     []ContactPoint
	Addresses   []Address
}

type HumanName struct {
	Use    string // enumerated
	Family phi.Sensitive[string]
	Given  []phi.Sensitive[string]
	Text   phi.Sensitive[string]
}

// IdentifierKind is "MR" for a medical record number, otherwise "other".
type IdentifierKind string

const (
	KindMRN   IdentifierKind = "MR"
	KindOther IdentifierKind = "other"
)

type Identifier struct {
	Use   string // enumerated
	Kind  IdentifierKind
	Value phi.Sensitive[string]
}

type ContactPoint struct {
	System string // enumerated
	Use    string // enumerated
	Value  phi.Sensitive[string]
}

type Address struct {
	Use        string // enumerated
	Line       []phi.Sensitive[string]
	City       phi.Sensitive[string]
	State      phi.Sensitive[string]
	PostalCode phi.Sensitive[string]
	Country    phi.Sensitive[string]
}

// MRN returns the first identifier of kind MR.
func (p Patient) MRN() (phi.Sensitive[string], bool) {
	for _, id := range p.Identifiers {
		if id.Kind == KindMRN {
			return id.Value, true
		}
	}
	return phi.Sensitive[string]{}, false
}

// Read decodes one Patient resource from r. It reads at most opts.MaxBytes,
// rejects trailing data, duplicate keys, unknown keys (at any depth, matched
// case-sensitively) and wrong types, and returns only *Error values.
func Read(r io.Reader, opts Options) (p Patient, err error) {
	defer func() {
		if recover() != nil { // a bug here must not become a panic text that quotes input
			p, err = Patient{}, fail(ReasonInternal, "", -1)
		}
	}()
	if r == nil {
		return Patient{}, fail(ReasonRead, "", -1)
	}
	g, ok := opts.grant()
	if !ok {
		return Patient{}, fail(ReasonOption, "", -1)
	}
	root, e := parse(r, opts.limit())
	if e != nil {
		return Patient{}, e
	}
	m := mapper{g}
	p, e = m.mapPatient(root)
	if e != nil {
		return Patient{}, e
	}
	return p, nil
}

// FromRequest decodes the request body. The body is limited with
// http.MaxBytesReader (w may be nil in tests) and the Content-Type must be
// application/fhir+json or application/json. The handler never sees the bytes.
func FromRequest(w http.ResponseWriter, r *http.Request, opts Options) (Patient, error) {
	if r == nil || r.Body == nil || r.Body == http.NoBody {
		return Patient{}, fail(ReasonRead, "", -1)
	}
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mt != "application/fhir+json" && mt != "application/json") {
		return Patient{}, fail(ReasonContentType, "", -1)
	}
	body := r.Body
	if w != nil {
		body = http.MaxBytesReader(w, body, int64(opts.limit()))
	}
	return Read(body, opts)
}

// ---- policies: the one place PHI is minted ----

type kind int

const (
	kName kind = iota
	kIdentifier
	kBirthDate
	kTelecom
	kAddress
)

const withheld = "[withheld]"

// mapper carries the grant of one read into every field it seals.
type mapper struct{ g grant.Grant }

// seal is the only call of phi.New in this package. Every PHI field, whatever
// its kind, is sealed under the read's grant (Options.Grant), one of the reviewed
// grants in ingest/grant. See docs/12-fhir-ingestion.md for the reasons. A field
// that needs a different grant from the rest of the record needs a reviewed
// change here. The kind is kept so that change is one line.
func (m mapper) seal(_ kind, v string) phi.Sensitive[string] {
	return phi.New(v, withheld, m.g.Policy())
}

func (m mapper) mapPatient(root *node) (Patient, *Error) {
	var p Patient
	if root.kind != kObject {
		return p, fail(ReasonType, "", root.off)
	}
	if e := onlyKeys(root, "", "resourceType", "id", "ward", "name", "identifier", "birthDate", "telecom", "address"); e != nil {
		return p, e
	}
	rt, ok := root.obj["resourceType"]
	if !ok {
		return p, fail(ReasonMissing, "resourceType", root.off)
	}
	if rt.kind != kString {
		return p, fail(ReasonType, "resourceType", rt.off)
	}
	if rt.str != "Patient" {
		return p, fail(ReasonResource, "resourceType", rt.off)
	}
	idn, ok := root.obj["id"]
	if !ok {
		return p, fail(ReasonMissing, "id", root.off)
	}
	var e *Error
	if p.ID, e = restricted(idn, "id", 64, func(r rune) bool { return alnum(r) || r == '-' || r == '.' }); e != nil {
		return Patient{}, e
	}
	if w, ok := root.obj["ward"]; ok {
		if p.Ward, e = restricted(w, "ward", 16, func(r rune) bool { return alnum(r) || r == '.' || r == '-' }); e != nil {
			return Patient{}, e
		}
	}
	if n, ok := root.obj["birthDate"]; ok {
		s, e := phiString(n, "birthDate")
		if e != nil {
			return Patient{}, e
		}
		if !validDate(s) {
			return Patient{}, fail(ReasonValue, "birthDate", n.off)
		}
		p.BirthDate = m.seal(kBirthDate, s)
	}
	if n, ok := root.obj["name"]; ok {
		if p.Names, e = mapArray(n, "name", m.mapName); e != nil {
			return Patient{}, e
		}
	}
	if n, ok := root.obj["identifier"]; ok {
		if p.Identifiers, e = mapArray(n, "identifier", m.mapIdentifier); e != nil {
			return Patient{}, e
		}
	}
	if n, ok := root.obj["telecom"]; ok {
		if p.Telecom, e = mapArray(n, "telecom", m.mapTelecom); e != nil {
			return Patient{}, e
		}
	}
	if n, ok := root.obj["address"]; ok {
		if p.Addresses, e = mapArray(n, "address", m.mapAddress); e != nil {
			return Patient{}, e
		}
	}
	return p, nil
}

func (m mapper) mapName(n *node, path string) (HumanName, *Error) {
	var h HumanName
	if e := onlyKeys(n, path, "use", "family", "given", "text"); e != nil {
		return h, e
	}
	var e *Error
	if h.Use, e = enum(n, path, "use", nameUse); e != nil {
		return HumanName{}, e
	}
	if h.Family, e = m.sealedField(n, path, "family", kName); e != nil {
		return HumanName{}, e
	}
	if h.Text, e = m.sealedField(n, path, "text", kName); e != nil {
		return HumanName{}, e
	}
	if g, ok := n.obj["given"]; ok {
		if h.Given, e = mapArray(g, path+".given", func(c *node, cp string) (phi.Sensitive[string], *Error) {
			s, e := phiString(c, cp)
			if e != nil {
				return phi.Sensitive[string]{}, e
			}
			return m.seal(kName, s), nil
		}); e != nil {
			return HumanName{}, e
		}
	}
	return h, nil
}

func (m mapper) mapIdentifier(n *node, path string) (Identifier, *Error) {
	id := Identifier{Kind: KindOther}
	if e := onlyKeys(n, path, "use", "type", "system", "value"); e != nil {
		return id, e
	}
	var e *Error
	if id.Use, e = enum(n, path, "use", identUse); e != nil {
		return Identifier{}, e
	}
	vn, ok := n.obj["value"]
	if !ok {
		return Identifier{}, fail(ReasonMissing, path+".value", n.off)
	}
	s, e := phiString(vn, path+".value")
	if e != nil {
		return Identifier{}, e
	}
	id.Value = m.seal(kIdentifier, s)
	// system is validated as a string and dropped: it is a URI chosen by the
	// sender and is not needed to tell an MRN from other identifiers here.
	if sn, ok := n.obj["system"]; ok {
		if _, e := phiString(sn, path+".system"); e != nil {
			return Identifier{}, e
		}
	}
	if t, ok := n.obj["type"]; ok {
		if id.Kind, e = m.mapIdentifierType(t, path+".type"); e != nil {
			return Identifier{}, e
		}
	}
	return id, nil
}

func (m mapper) mapIdentifierType(t *node, path string) (IdentifierKind, *Error) {
	if e := onlyKeys(t, path, "coding"); e != nil {
		return "", e
	}
	kindOut := KindOther
	cs, ok := t.obj["coding"]
	if !ok {
		return kindOut, nil
	}
	_, e := mapArray(cs, path+".coding", func(c *node, cp string) (struct{}, *Error) {
		if e := onlyKeys(c, cp, "system", "code", "display"); e != nil {
			return struct{}{}, e
		}
		for _, f := range []string{"system", "display"} {
			if v, ok := c.obj[f]; ok {
				if _, e := phiString(v, cp+"."+f); e != nil {
					return struct{}{}, e
				}
			}
		}
		if v, ok := c.obj["code"]; ok {
			s, e := phiString(v, cp+".code")
			if e != nil {
				return struct{}{}, e
			}
			if s == "MR" {
				kindOut = KindMRN
			}
		}
		return struct{}{}, nil
	})
	return kindOut, e
}

func (m mapper) mapTelecom(n *node, path string) (ContactPoint, *Error) {
	var c ContactPoint
	if e := onlyKeys(n, path, "system", "use", "value"); e != nil {
		return c, e
	}
	var e *Error
	if c.System, e = enum(n, path, "system", telecomSystem); e != nil {
		return ContactPoint{}, e
	}
	if c.Use, e = enum(n, path, "use", telecomUse); e != nil {
		return ContactPoint{}, e
	}
	vn, ok := n.obj["value"]
	if !ok {
		return ContactPoint{}, fail(ReasonMissing, path+".value", n.off)
	}
	s, e := phiString(vn, path+".value")
	if e != nil {
		return ContactPoint{}, e
	}
	c.Value = m.seal(kTelecom, s)
	return c, nil
}

func (m mapper) mapAddress(n *node, path string) (Address, *Error) {
	var a Address
	if e := onlyKeys(n, path, "use", "line", "city", "state", "postalCode", "country"); e != nil {
		return a, e
	}
	var e *Error
	if a.Use, e = enum(n, path, "use", addressUse); e != nil {
		return Address{}, e
	}
	if l, ok := n.obj["line"]; ok {
		if a.Line, e = mapArray(l, path+".line", func(c *node, cp string) (phi.Sensitive[string], *Error) {
			s, e := phiString(c, cp)
			if e != nil {
				return phi.Sensitive[string]{}, e
			}
			return m.seal(kAddress, s), nil
		}); e != nil {
			return Address{}, e
		}
	}
	for _, f := range []struct {
		key string
		dst *phi.Sensitive[string]
	}{{"city", &a.City}, {"state", &a.State}, {"postalCode", &a.PostalCode}, {"country", &a.Country}} {
		if *f.dst, e = m.sealedField(n, path, f.key, kAddress); e != nil {
			return Address{}, e
		}
	}
	return a, nil
}

// ---- helpers ----

var (
	nameUse       = set("usual", "official", "temp", "nickname", "anonymous", "old", "maiden")
	identUse      = set("usual", "official", "temp", "secondary", "old")
	telecomSystem = set("phone", "fax", "email", "pager", "url", "sms", "other")
	telecomUse    = set("home", "work", "temp", "old", "mobile")
	addressUse    = set("home", "work", "temp", "old", "billing")
)

func set(v ...string) map[string]bool {
	m := make(map[string]bool, len(v))
	for _, s := range v {
		m[s] = true
	}
	return m
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// onlyKeys checks that n is an object whose keys are all in allowed. The error
// names the parent path and the position, never the offending key.
func onlyKeys(n *node, path string, allowed ...string) *Error {
	if n.kind != kObject {
		return fail(ReasonType, path, n.off)
	}
	ok := set(allowed...)
	for _, k := range n.keys {
		if !ok[k] {
			return fail(ReasonUnknown, path, n.obj[k].off)
		}
	}
	return nil
}

func mapArray[T any](n *node, path string, f func(*node, string) (T, *Error)) ([]T, *Error) {
	if n.kind != kArray {
		return nil, fail(ReasonType, path, n.off)
	}
	if len(n.arr) > maxItems {
		return nil, fail(ReasonComplex, path, n.off)
	}
	out := make([]T, 0, len(n.arr))
	for i, c := range n.arr {
		v, e := f(c, path+"["+strconv.Itoa(i)+"]")
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, nil
}

func enum(n *node, path, key string, allowed map[string]bool) (string, *Error) {
	c, ok := n.obj[key]
	if !ok {
		return "", nil
	}
	p := join(path, key)
	if c.kind != kString {
		return "", fail(ReasonType, p, c.off)
	}
	if !allowed[c.str] {
		return "", fail(ReasonValue, p, c.off)
	}
	return c.str, nil
}

// phiString checks that n is an acceptable string value.
func phiString(n *node, path string) (string, *Error) {
	if n.kind != kString {
		return "", fail(ReasonType, path, n.off)
	}
	s := n.str
	if s == "" || len(s) > maxString || !utf8.ValidString(s) {
		return "", fail(ReasonValue, path, n.off)
	}
	for _, r := range s {
		if r == utf8.RuneError || unicode.IsControl(r) {
			return "", fail(ReasonValue, path, n.off)
		}
	}
	return s, nil
}

func (m mapper) sealedField(n *node, path, key string, k kind) (phi.Sensitive[string], *Error) {
	c, ok := n.obj[key]
	if !ok {
		return phi.Sensitive[string]{}, nil
	}
	s, e := phiString(c, join(path, key))
	if e != nil {
		return phi.Sensitive[string]{}, e
	}
	return m.seal(k, s), nil
}

func alnum(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
}

// restricted accepts only ASCII characters from ok, so a plain field cannot
// carry free text such as a name.
func restricted(n *node, path string, max int, ok func(rune) bool) (string, *Error) {
	if n.kind != kString {
		return "", fail(ReasonType, path, n.off)
	}
	if n.str == "" || len(n.str) > max {
		return "", fail(ReasonValue, path, n.off)
	}
	for _, r := range n.str {
		if !ok(r) {
			return "", fail(ReasonValue, path, n.off)
		}
	}
	return n.str, nil
}

// validDate accepts the FHIR date forms. The time package's error text quotes
// its input, so only whether it succeeded is used.
func validDate(s string) bool {
	var layout string
	switch len(s) {
	case 4:
		layout = "2006"
	case 7:
		layout = "2006-01"
	case 10:
		layout = "2006-01-02"
	default:
		return false
	}
	t, err := time.Parse(layout, s)
	return err == nil && t.Year() >= 1800
}
