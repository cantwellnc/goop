package sinklib

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"

	"goop/trusted/phi"
)

// Response sinks: PHI leaves in an HTTP response body only through WriteJSON and
// WriteHTML. The caller describes the body with typed fields (plain values and
// phi.Sensitive values) and never holds the raw PHI. Sensitive fields are
// concretized against phi.SinkAPIResponse: a policy that does not admit that sink
// sends the field's default, exactly as for logs.
//
// Errors are static values built from no input, so they cannot carry a field value.
var (
	ErrBadStatus    = errors.New("sinklib: status code cannot carry a PHI response body")
	ErrEmptyKey     = errors.New("sinklib: empty JSON key")
	ErrDuplicateKey = errors.New("sinklib: duplicate JSON key in one object")
	ErrTooDeep      = errors.New("sinklib: JSON nesting too deep")
	ErrTooLarge     = errors.New("sinklib: response body too large")
)

const (
	maxDepth = 16
	maxBody  = 4 << 20
)

// Withheld lists the fields whose policy did not admit phi.SinkAPIResponse, so the
// response carried their default. Entries are the caller's keys and labels (JSON
// paths such as "patient.name" or "visits[1].note"), never values. An empty list
// means every Sensitive field was sent as real data.
type Withheld []string

// WithheldError is returned by Withheld.Err. Its text names fields only.
type WithheldError struct{ Fields []string }

func (e *WithheldError) Error() string {
	return "sinklib: fields withheld by policy: " + strings.Join(e.Fields, ", ")
}

// Err returns a *WithheldError if any field was withheld, else nil. Use it in tests
// and in handlers that must not degrade silently.
func (w Withheld) Err() error {
	if len(w) == 0 {
		return nil
	}
	return &WithheldError{Fields: append([]string(nil), w...)}
}

// ---------------------------------------------------------------- JSON

type jsonKind int

const (
	jStr jsonKind = iota
	jInt
	jBool
	jPHIStr
	jPHIInt
	jObj
	jArr
)

// JSONField is one key and typed value of a JSON object. Fields keep their order.
// There is no way to build one from `any`, a struct or a map.
type JSONField struct {
	key  string
	kind jsonKind
	s    string
	n    int64
	b    bool
	ps   phi.Sensitive[string]
	pn   phi.Sensitive[int64]
	obj  []JSONField
	arr  [][]JSONField
}

// Redact under fmt: the field holds plain data and Sensitive values in unexported fields.
func (JSONField) String() string               { return "[JSONField]" }
func (JSONField) GoString() string             { return "[JSONField]" }
func (JSONField) Format(f fmtState, _ rune)    { f.Write([]byte("[JSONField]")) }
func (JSONField) MarshalJSON() ([]byte, error) { return []byte(`"[JSONField]"`), nil }

// fmtState is fmt.State; named so the redaction methods above stay one line.
type fmtState = fmt.State

func JSONStr(key, v string) JSONField       { return JSONField{key: key, kind: jStr, s: v} }
func JSONInt(key string, v int64) JSONField { return JSONField{key: key, kind: jInt, n: v} }
func JSONBool(key string, v bool) JSONField { return JSONField{key: key, kind: jBool, b: v} }

// JSONPHI sends a Sensitive string if its policy admits phi.SinkAPIResponse, else its default.
func JSONPHI(key string, s phi.Sensitive[string]) JSONField {
	return JSONField{key: key, kind: jPHIStr, ps: s}
}

// JSONPHIInt is JSONPHI for integers. JSON numbers above 2^53 lose precision in JavaScript clients.
func JSONPHIInt(key string, s phi.Sensitive[int64]) JSONField {
	return JSONField{key: key, kind: jPHIInt, pn: s}
}

// JSONObj nests an object. JSONArr nests an array of objects.
func JSONObj(key string, fs ...JSONField) JSONField {
	return JSONField{key: key, kind: jObj, obj: fs}
}
func JSONArr(key string, items ...[]JSONField) JSONField {
	return JSONField{key: key, kind: jArr, arr: items}
}

// JSONItem builds one element for JSONArr.
func JSONItem(fs ...JSONField) []JSONField { return fs }

type jsonBuilder struct {
	buf      bytes.Buffer
	withheld Withheld
}

func (b *jsonBuilder) str(s string) {
	// encoding/json escapes quotes, backslashes, control characters, U+2028/2029
	// and < > & (as < ...), and replaces invalid UTF-8. It cannot fail on a string.
	enc, _ := json.Marshal(s)
	b.buf.Write(enc)
}

func (b *jsonBuilder) object(fs []JSONField, path string, depth int) error {
	if depth > maxDepth {
		return ErrTooDeep
	}
	b.buf.WriteByte('{')
	seen := make(map[string]struct{}, len(fs))
	for i, f := range fs {
		if f.key == "" {
			return ErrEmptyKey
		}
		if _, dup := seen[f.key]; dup {
			return ErrDuplicateKey
		}
		seen[f.key] = struct{}{}
		if i > 0 {
			b.buf.WriteByte(',')
		}
		b.str(f.key)
		b.buf.WriteByte(':')
		p := f.key
		if path != "" {
			p = path + "." + f.key
		}
		if err := b.value(f, p, depth); err != nil {
			return err
		}
		if b.buf.Len() > maxBody {
			return ErrTooLarge
		}
	}
	b.buf.WriteByte('}')
	return nil
}

func (b *jsonBuilder) value(f JSONField, path string, depth int) error {
	switch f.kind {
	case jStr:
		b.str(f.s)
	case jInt:
		b.buf.WriteString(strconv.FormatInt(f.n, 10))
	case jBool:
		b.buf.WriteString(strconv.FormatBool(f.b))
	case jPHIStr:
		if !phi.Admits(f.ps, phi.SinkAPIResponse) {
			b.withheld = append(b.withheld, path)
		}
		b.str(phi.Concretize(f.ps, phi.SinkAPIResponse))
	case jPHIInt:
		if !phi.Admits(f.pn, phi.SinkAPIResponse) {
			b.withheld = append(b.withheld, path)
		}
		b.buf.WriteString(strconv.FormatInt(phi.Concretize(f.pn, phi.SinkAPIResponse), 10))
	case jObj:
		return b.object(f.obj, path, depth+1)
	case jArr:
		b.buf.WriteByte('[')
		for i, item := range f.arr {
			if i > 0 {
				b.buf.WriteByte(',')
			}
			if err := b.object(item, path+"["+strconv.Itoa(i)+"]", depth+1); err != nil {
				return err
			}
		}
		b.buf.WriteByte(']')
	}
	return nil
}

// WriteJSON writes a JSON object body with status. The top level is always an object
// (never an array), which avoids legacy JSON-hijacking. The body is built completely
// before anything is written: on a build error nothing of the caller's data is sent, a
// fixed `{"error":"internal"}` 500 goes out instead, and the error is returned.
// The returned Withheld lists fields that were sent as their default.
func WriteJSON(w http.ResponseWriter, status int, fs ...JSONField) (Withheld, error) {
	if !statusOK(status) {
		writeFixed(w, jsonType, `{"error":"internal"}`)
		return nil, ErrBadStatus
	}
	var b jsonBuilder
	if err := b.object(fs, "", 0); err != nil {
		writeFixed(w, jsonType, `{"error":"internal"}`)
		return nil, err
	}
	if b.buf.Len() > maxBody {
		writeFixed(w, jsonType, `{"error":"internal"}`)
		return nil, ErrTooLarge
	}
	return b.withheld, send(w, status, jsonType, b.buf.Bytes())
}

// ---------------------------------------------------------------- HTML

type htmlKind int

const (
	hHeading htmlKind = iota
	hText
	hRow
	hPHIText
	hPHIRow
)

// HTMLItem is one block of an HTML page: built only from the constructors below.
type HTMLItem struct {
	kind  htmlKind
	label string
	s     string
	ps    phi.Sensitive[string]
}

func (HTMLItem) String() string               { return "[HTMLItem]" }
func (HTMLItem) GoString() string             { return "[HTMLItem]" }
func (HTMLItem) Format(f fmtState, _ rune)    { f.Write([]byte("[HTMLItem]")) }
func (HTMLItem) MarshalJSON() ([]byte, error) { return []byte(`"[HTMLItem]"`), nil }

func HTMLHeading(text string) HTMLItem { return HTMLItem{kind: hHeading, s: text} }
func HTMLText(text string) HTMLItem    { return HTMLItem{kind: hText, s: text} }

// HTMLRow is "label: value" with a plain value. HTMLPHIRow and HTMLPHIText take a
// Sensitive string, concretized against phi.SinkAPIResponse. Labels should be constants:
// they are also what Withheld reports.
func HTMLRow(label, v string) HTMLItem { return HTMLItem{kind: hRow, label: label, s: v} }
func HTMLPHIRow(label string, s phi.Sensitive[string]) HTMLItem {
	return HTMLItem{kind: hPHIRow, label: label, ps: s}
}
func HTMLPHIText(s phi.Sensitive[string]) HTMLItem { return HTMLItem{kind: hPHIText, ps: s} }

// esc escapes for an HTML text node using html.EscapeString (& < > " '), after
// replacing invalid UTF-8 and NUL. html/template is NOT used: it is a contextual
// escaper for templates that put data into attributes, URLs, scripts and styles.
// This sink has no such contexts. The structure is generated here from a closed set
// of items, and every caller string lands in an element's text content, so one
// context-free escape is complete and there is no caller-supplied template (the usual
// escape hatch: template.HTML, FuncMap, a template parsed from data). If a future
// item puts data in an attribute or URL, it needs its own, reviewed, escaper.
func esc(s string) string {
	s = strings.ToValidUTF8(s, "�")
	s = strings.ReplaceAll(s, "\x00", "�")
	return html.EscapeString(s)
}

// WriteHTML writes a complete HTML page (title, then items in order). Like WriteJSON it
// builds the page first, returns the Withheld fields, and on error sends a fixed page.
func WriteHTML(w http.ResponseWriter, status int, title string, items ...HTMLItem) (Withheld, error) {
	const fixed = "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>Error</title></head><body><p>Internal error</p></body></html>"
	if !statusOK(status) {
		writeFixed(w, htmlType, fixed)
		return nil, ErrBadStatus
	}
	var b strings.Builder
	var withheld Withheld
	b.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\">")
	b.WriteString("<meta name=\"referrer\" content=\"no-referrer\"><meta name=\"robots\" content=\"noindex,nofollow\">")
	b.WriteString("<title>" + esc(title) + "</title></head><body><h1>" + esc(title) + "</h1>")
	for i, it := range items {
		name := "item[" + strconv.Itoa(i) + "]"
		if it.label != "" {
			name = it.label
		}
		val := it.s
		switch it.kind {
		case hPHIText, hPHIRow:
			if !phi.Admits(it.ps, phi.SinkAPIResponse) {
				withheld = append(withheld, name)
			}
			val = phi.Concretize(it.ps, phi.SinkAPIResponse)
		}
		switch it.kind {
		case hHeading:
			b.WriteString("<h2>" + esc(it.s) + "</h2>")
		case hText, hPHIText:
			b.WriteString("<p>" + esc(val) + "</p>")
		case hRow, hPHIRow:
			b.WriteString("<p><strong>" + esc(it.label) + ":</strong> " + esc(val) + "</p>")
		}
		if b.Len() > maxBody {
			writeFixed(w, htmlType, fixed)
			return nil, ErrTooLarge
		}
	}
	b.WriteString("</body></html>")
	if b.Len() > maxBody {
		writeFixed(w, htmlType, fixed)
		return nil, ErrTooLarge
	}
	return withheld, send(w, status, htmlType, []byte(b.String()))
}

// ---------------------------------------------------------------- shared

const (
	jsonType = "application/json; charset=utf-8"
	htmlType = "text/html; charset=utf-8"
)

// statusOK admits 2xx with a body and 4xx/5xx. Redirects are refused (Location is a
// header the sink cannot protect) and so are statuses that forbid a body.
func statusOK(code int) bool {
	switch {
	case code == http.StatusNoContent || code == http.StatusResetContent:
		return false
	case code >= 200 && code <= 299, code >= 400 && code <= 599:
		return true
	}
	return false
}

// setHeaders overrides what a PHI response must not inherit from earlier middleware.
func setHeaders(h http.Header, contentType string, n int) {
	h.Set("Content-Type", contentType)
	h.Set("Content-Length", strconv.Itoa(n))
	h.Set("Cache-Control", "no-store")
	h.Set("Pragma", "no-cache") // HTTP/1.0 caches
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Robots-Tag", "noindex, nofollow")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	// Even if escaping were wrong, a page with this policy runs no script and loads nothing.
	h.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Frame-Options", "DENY")
	h.Del("ETag") // validators invite conditional requests and shared caches
	h.Del("Last-Modified")
	h.Del("Content-Encoding") // a body sent here is the bytes built here
	// CDNs honour these over Cache-Control, so one set by earlier middleware could
	// still get PHI cached at the edge (audit H1). Expires and Age are freshness
	// for shared caches. CORS headers are left alone: see docs/11-http-sinks.md.
	for _, k := range []string{"CDN-Cache-Control", "Cloudflare-CDN-Cache-Control", "Surrogate-Control", "Expires", "Age"} {
		h.Del(k)
	}
}

// ErrWrite is returned when the response writer fails. The writer's own error is
// dropped, not wrapped: a wrapping writer (compression, tracing) may quote the
// bytes it was given, which are the PHI body (audit H2). Well-known sentinels are
// kept, so errors.Is(err, context.Canceled) and the like still work.
var ErrWrite = errors.New("sinklib: write response failed (writer detail withheld)")

var writeSentinels = []error{context.Canceled, context.DeadlineExceeded, http.ErrHandlerTimeout, http.ErrBodyNotAllowed, http.ErrHijacked}

func writeFailure(err error) error {
	for _, s := range writeSentinels {
		if errors.Is(err, s) {
			return fmt.Errorf("%w: %w", ErrWrite, s)
		}
	}
	return ErrWrite
}

func send(w http.ResponseWriter, status int, contentType string, body []byte) error {
	setHeaders(w.Header(), contentType, len(body))
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		return writeFailure(err)
	}
	return nil
}

func writeFixed(w http.ResponseWriter, contentType, body string) {
	setHeaders(w.Header(), contentType, len(body))
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = w.Write([]byte(body))
}
