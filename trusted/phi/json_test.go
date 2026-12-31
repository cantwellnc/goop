package phi

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type addr struct {
	City phi_   `json:"city" phi:"api-response"`
	Zip  phi_   `json:"zip"  phi:"-"`
	Kind string `json:"kind"`
}

type phi_ = Sensitive[string]

type visit struct {
	ID      string             `json:"id"`
	Name    phi_               `json:"name" phi:"clinician-ui, api-response"`
	Age     Sensitive[int64]   `json:"age" phi:"log"`
	Tags    []phi_             `json:"tags" phi:"database"`
	Home    *addr              `json:"home"`
	Past    []addr             `json:"past"`
	ByCode  map[string]phi_    `json:"by_code" phi:"analytics"`
	Missing phi_               `json:"missing" phi:"log"`
	Null    phi_               `json:"null" phi:"log"`
	Ptr     *Sensitive[string] `json:"ptr" phi:"log"`
	Nested  map[string][]addr  `json:"nested"`
	hidden  Sensitive[string]
}

const body = `{"id":"v1","name":"Jane Roe","age":42,"tags":["t1","t2"],
"home":{"city":"Springfield","zip":"12345","kind":"home"},
"past":[{"city":"Shelbyville","zip":"54321"}],
"by_code":{"a":"A1"},"null":null,"ptr":"P1","nested":{"x":[{"city":"Ogdenville"}]},
"unknown":"ignored","hidden":"nope"}`

func TestDecodeJSON(t *testing.T) {
	var v visit
	if err := DecodeJSON([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	type c struct {
		name      string
		got       string
		admit, no []Sink
	}
	cases := []c{
		{"name", Reveal(v.Name), []Sink{SinkClinicianUI, SinkAPIResponse}, []Sink{SinkLog}},
		{"tags[1]", Reveal(v.Tags[1]), []Sink{SinkDatabase}, []Sink{SinkLog}},
		{"home.city", Reveal(v.Home.City), []Sink{SinkAPIResponse}, []Sink{SinkLog}},
		{"home.zip", Reveal(v.Home.Zip), nil, []Sink{SinkLog, SinkAPIResponse, SinkDatabase}},
		{"past[0].city", Reveal(v.Past[0].City), []Sink{SinkAPIResponse}, []Sink{SinkDatabase}},
		{"by_code.a", Reveal(v.ByCode["a"]), []Sink{SinkAnalytics}, []Sink{SinkLog}},
		{"ptr", Reveal(*v.Ptr), []Sink{SinkLog}, nil},
		{"nested", Reveal(v.Nested["x"][0].City), []Sink{SinkAPIResponse}, []Sink{SinkLog}},
	}
	want := map[string]string{"name": "Jane Roe", "tags[1]": "t2", "home.city": "Springfield", "home.zip": "12345",
		"past[0].city": "Shelbyville", "by_code.a": "A1", "ptr": "P1", "nested": "Ogdenville"}
	for _, k := range cases {
		if k.got != want[k.name] {
			t.Errorf("%s = %q, want %q", k.name, k.got, want[k.name])
		}
		for _, s := range k.admit {
			if !admitsAny(v, k.name, s) {
				t.Errorf("%s should admit %s", k.name, s)
			}
		}
		for _, s := range k.no {
			if admitsAny(v, k.name, s) {
				t.Errorf("%s must not admit %s", k.name, s)
			}
		}
	}
	if Reveal(v.Age) != 42 || !Admits(v.Age, SinkLog) || Concretize(v.Age, SinkAPIResponse) != 0 {
		t.Error("age: value, policy or zero default wrong")
	}
	for _, s := range []Sensitive[string]{v.Missing, v.Null, v.hidden} {
		if Reveal(s) != "" || Admits(s, SinkLog) {
			t.Error("absent, null and unexported fields must stay zero and admit nothing")
		}
	}
	if v.ID != "v1" || v.Home.Kind != "home" {
		t.Error("plain fields not decoded")
	}
}

func admitsAny(v visit, name string, s Sink) bool {
	switch name {
	case "name":
		return Admits(v.Name, s)
	case "tags[1]":
		return Admits(v.Tags[1], s)
	case "home.city":
		return Admits(v.Home.City, s)
	case "home.zip":
		return Admits(v.Home.Zip, s)
	case "past[0].city":
		return Admits(v.Past[0].City, s)
	case "by_code.a":
		return Admits(v.ByCode["a"], s)
	case "ptr":
		return Admits(*v.Ptr, s)
	case "nested":
		return Admits(v.Nested["x"][0].City, s)
	}
	panic(name)
}

func TestDecodeJSONTags(t *testing.T) {
	type untagged struct {
		N Sensitive[string] `json:"n"`
	}
	type untaggedSlice struct {
		N []Sensitive[string]
	}
	type typo struct {
		N Sensitive[string] `phi:"logs"`
	}
	type inner struct{ N Sensitive[string] }
	type deep struct {
		Items []inner `phi:"log"` // the tag does not reach past a struct: inner.N needs its own
	}
	type embedded struct {
		addrHolder
	}
	for _, v := range []any{&untagged{}, &untaggedSlice{}, &typo{}, &deep{}, &embedded{}} {
		var te *TagError
		if err := DecodeJSON([]byte(`{}`), v); !errors.As(err, &te) {
			t.Errorf("%T: want TagError even with no data, got %v", v, err)
		}
	}
	for _, v := range []any{nil, untagged{}, (*untagged)(nil), new(string), new(Sensitive[string])} {
		if err := DecodeJSON([]byte(`{}`), v); !errors.Is(err, ErrJSONTarget) {
			t.Errorf("%T: want ErrJSONTarget, got %v", v, err)
		}
	}
}

type addrHolder struct {
	N Sensitive[string] `phi:"log"`
}

// Errors must never quote the input: json's own errors can hold a number or a character.
func TestDecodeJSONErrorsNeverEchoInput(t *testing.T) {
	type num struct {
		N Sensitive[int64] `json:"n" phi:"log"`
		P int64            `json:"p"`
	}
	for in, want := range map[string]error{
		`{"n":"Secret-Jane-77"}`:         ErrJSONType,
		`{"n":98765432109876543210}`:     ErrJSONType,
		`{"p":98765432109876543210}`:     ErrJSONType,
		`{"p":"Secret-Jane-77"}`:         ErrJSONType,
		`{"n":Secret-Jane-77}`:           ErrJSONSyntax,
		`{"n":1} {"n":"Secret-Jane-77"}`: ErrJSONSyntax,
		`{"n":1`:                         ErrJSONSyntax,
	} {
		var v num
		err := DecodeJSON([]byte(in), &v)
		if !errors.Is(err, want) {
			t.Errorf("%s: want %v, got %v", in, want, err)
		}
		if err != nil && (strings.Contains(err.Error(), "Secret") || strings.Contains(err.Error(), "98765")) {
			t.Errorf("%s: error quotes input: %v", in, err)
		}
	}
}

// Decoding cannot relabel a Sensitive that was already there, and plain json.Unmarshal
// (outside DecodeJSON) mints values that admit nothing.
func TestDecodeJSONCannotRelabel(t *testing.T) {
	type one struct {
		N Sensitive[string] `json:"n" phi:"log"`
		M Sensitive[string] `json:"m" phi:"log"`
	}
	v := one{N: New("kept", "", AllowOnly(SinkClinicianUI))}
	if err := DecodeJSON([]byte(`{"m":"x"}`), &v); err != nil {
		t.Fatal(err)
	}
	if Admits(v.N, SinkLog) || !Admits(v.N, SinkClinicianUI) || !Admits(v.M, SinkLog) {
		t.Fatal("an existing value was relabelled, or the decoded one was not sealed")
	}
	var w one
	if err := json.Unmarshal([]byte(`{"n":"raw"}`), &w); err != nil {
		t.Fatal(err)
	}
	if Reveal(w.N) != "raw" || Admits(w.N, SinkLog) || Concretize(w.N, SinkLog) != "" {
		t.Fatal("plain json.Unmarshal must give a value that admits nothing")
	}
}
