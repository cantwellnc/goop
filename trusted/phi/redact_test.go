package phi

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const secret = "Jane-Q-Secret-4711"

// holder has Sensitive values in exported and unexported fields, directly, by pointer,
// in containers and nested. fmt cannot call methods on unexported fields, so only the
// storage of Sensitive (a pointer to an unexported type) keeps those redacted.
type holder struct {
	Pub    Sensitive[string]
	priv   Sensitive[string]
	PubP   *Sensitive[string]
	privP  *Sensitive[string]
	List   []Sensitive[string]
	list   []Sensitive[string]
	byKey  map[string]Sensitive[string]
	Inner  inner
	inner  inner
	num    Sensitive[int64]
	bytes_ Sensitive[[]byte]
}

type inner struct {
	Pub  Sensitive[string]
	priv Sensitive[string]
}

func newHolder() holder {
	s := New(secret, "", AllowOnly(SinkLog))
	return holder{
		Pub: s, priv: s, PubP: &s, privP: &s,
		List: []Sensitive[string]{s}, list: []Sensitive[string]{s},
		byKey: map[string]Sensitive[string]{"k": s},
		Inner: inner{s, s}, inner: inner{s, s},
		num:    New(int64(987654321123), 0, nil),
		bytes_: New([]byte(secret), nil, nil),
	}
}

func TestNoCleartextUnderFmt(t *testing.T) {
	h := newHolder()
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%T", "%p", "%t", "%o", "%e", "%U", "%c", "%b", "%8.3v", "%-+#v"}
	for _, v := range []any{h, &h, []holder{h}, map[string]holder{"x": h}, struct{ h holder }{h}, h.priv, &h.priv, h.inner} {
		for _, verb := range verbs {
			out := fmt.Sprintf(verb, v)
			if strings.Contains(out, secret) || strings.Contains(out, "987654321123") ||
				strings.Contains(strings.ToLower(out), fmt.Sprintf("%x", secret)) {
				t.Errorf("fmt %s of %T printed cleartext: %s", verb, v, out)
			}
		}
		for _, out := range []string{fmt.Sprint(v), fmt.Sprintln(v)} {
			if strings.Contains(out, secret) {
				t.Errorf("Sprint of %T printed cleartext: %s", v, out)
			}
		}
	}
}

func TestNoCleartextUnderEncoders(t *testing.T) {
	h := newHolder()
	check := func(what string, b []byte) {
		t.Helper()
		if bytes.Contains(b, []byte(secret)) {
			t.Errorf("%s printed cleartext: %s", what, b)
		}
	}
	b, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	check("json", b)
	if !bytes.Contains(b, []byte(`"Pub":"[PHI]"`)) {
		t.Errorf("json: exported field not redacted to [PHI]: %s", b)
	}
	b, _ = xml.Marshal(h)
	check("xml", b)
	var gb bytes.Buffer
	_ = gob.NewEncoder(&gb).Encode(h) // may fail; must not leak either way
	check("gob", gb.Bytes())
	for _, mk := range []func(*bytes.Buffer) slog.Handler{
		func(w *bytes.Buffer) slog.Handler { return slog.NewTextHandler(w, nil) },
		func(w *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(w, nil) },
	} {
		var lb bytes.Buffer
		slog.New(mk(&lb)).Info("m", "h", h, "p", &h, "s", h.priv, "i", h.inner)
		check("slog", lb.Bytes())
	}
}

// The redaction is defense in depth, so the value must still be there for trusted code.
func TestStorageRoundTrip(t *testing.T) {
	s := New(secret, "dflt", AllowOnly(SinkLog))
	c := s // copies share the sealed value, which never changes
	if Reveal(c) != secret || Concretize(c, SinkLog) != secret || Concretize(c, SinkAnalytics) != "dflt" {
		t.Fatal("copy lost the value or policy")
	}
	var z Sensitive[string]
	if Reveal(z) != "" || Concretize(z, SinkLog) != "" || Admits(z, SinkLog) {
		t.Fatal("zero value must hold nothing and admit nothing")
	}
}
