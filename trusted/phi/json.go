package phi

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
)

// Decoding JSON into Sensitive fields. An ingestion adapter declares a struct whose
// PHI fields are Sensitive and names each field's sinks in a `phi` tag:
//
//	type Patient struct {
//		ID   string                `json:"id"`
//		Name phi.Sensitive[string] `json:"name" phi:"clinician-ui,api-response"`
//		Note phi.Sensitive[string] `json:"note" phi:"-"` // admits no sink
//	}
//	var p Patient
//	err := phi.DecodeJSON(body, &p)
//
// DecodeJSON is the policy-minting counterpart of New: phicheck allows it only in
// ingest and trusted packages (PHI005). The tag on the nearest enclosing struct field
// applies, through pointers, slices, arrays and map values, so `phi:"log"` on a
// []Sensitive[string] covers every element. Each decoded Sensitive gets
// AllowOnly(those sinks) and T's zero value as its default. A field that is absent or
// null stays a zero Sensitive, which admits nothing.

var (
	// ErrJSONTarget: v is not a non-nil pointer to a struct (other than Sensitive itself,
	// which has no field to carry a tag).
	ErrJSONTarget = errors.New("phi: DecodeJSON needs a non-nil pointer to a struct")
	// ErrJSONSyntax: the input is not valid JSON.
	ErrJSONSyntax = errors.New("phi: invalid JSON")
	// ErrJSONType: a JSON value does not fit the Go field it was decoded into.
	ErrJSONType = errors.New("phi: JSON value has the wrong type for its field")
)

// TagError reports a Sensitive field without a usable `phi` tag. Field is a path of
// Go field names from the struct type (never data).
type TagError struct{ Field, Problem string }

func (e *TagError) Error() string { return "phi: field " + e.Field + ": " + e.Problem }

var knownSinks = map[Sink]bool{
	SinkLog: true, SinkClinicianUI: true, SinkAnalytics: true, SinkDatabase: true, SinkAPIResponse: true,
}

// DecodeJSON decodes one JSON value into the struct v points to, as json.Unmarshal
// does (unknown keys are ignored), and gives every decoded Sensitive the policy its
// `phi` tag names. The tags are checked against v's type before anything is decoded,
// so a missing or misspelt tag is an error even for a field the input lacks.
//
// Errors never quote the input: json's own errors (which can contain a number or a
// character from the data) are replaced by ErrJSONSyntax and ErrJSONType.
// On error v may be partly filled; any Sensitive in it admits nothing.
// RESTRICTED: phicheck allows calls only in ingest and trusted packages.
func DecodeJSON(data []byte, v any) error {
	rv := reflect.ValueOf(v)
	if !rv.IsValid() || rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct || isSensitive(rv.Elem().Type()) {
		return ErrJSONTarget
	}
	if err := checkTags(rv.Elem().Type(), "", rv.Elem().Type().Name(), map[reflect.Type]bool{}); err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) || errors.Is(err, errSensitiveType) {
			return ErrJSONType
		}
		return ErrJSONSyntax // also trailing data after the value
	}
	sealAll(rv.Elem(), nil)
	return nil
}

var sealerType = reflect.TypeFor[sealer]()

// sealer is implemented by *Sensitive[T]. It is unexported, so only this package can
// give a decoded value its policy.
type sealer interface{ seal(Policy) }

func isSensitive(t reflect.Type) bool { return reflect.PointerTo(t).Implements(sealerType) }

// checkTags walks the type (not the data). tag is the `phi` tag in force ("" for none).
func checkTags(t reflect.Type, tag, path string, seen map[reflect.Type]bool) error {
	if isSensitive(t) {
		if tag == "" {
			return &TagError{Field: path, Problem: "Sensitive field has no phi tag (name its sinks, or phi:\"-\" for none)"}
		}
		if tag == "-" {
			return nil
		}
		for _, s := range strings.Split(tag, ",") {
			if !knownSinks[Sink(strings.TrimSpace(s))] {
				return &TagError{Field: path, Problem: "phi tag names an unknown sink"}
			}
		}
		return nil
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return checkTags(t.Elem(), tag, path+"[]", seen)
	case reflect.Map:
		if isSensitive(t.Key()) {
			return &TagError{Field: path, Problem: "Sensitive map keys are not supported"}
		}
		return checkTags(t.Elem(), tag, path+"[]", seen)
	case reflect.Struct:
		if seen[t] {
			return nil
		}
		seen[t] = true
		defer delete(seen, t)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				// json ignores an unexported field, but decodes the exported fields of an
				// unexported embedded struct, which reflection here cannot then seal.
				if f.Anonymous && holdsSensitive(f.Type, map[reflect.Type]bool{}) {
					return &TagError{Field: path + "." + f.Name, Problem: "Sensitive inside an unexported embedded struct cannot be sealed; export it or name the field"}
				}
				continue
			}
			if err := checkTags(f.Type, f.Tag.Get("phi"), path+"."+f.Name, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

func holdsSensitive(t reflect.Type, seen map[reflect.Type]bool) bool {
	if isSensitive(t) {
		return true
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return holdsSensitive(t.Elem(), seen)
	case reflect.Map:
		return holdsSensitive(t.Key(), seen) || holdsSensitive(t.Elem(), seen)
	case reflect.Struct:
		if seen[t] {
			return false
		}
		seen[t] = true
		for i := 0; i < t.NumField(); i++ {
			if holdsSensitive(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// sealAll gives every Sensitive that UnmarshalJSON just filled the policy of its tag.
func sealAll(v reflect.Value, p Policy) {
	if v.CanAddr() && isSensitive(v.Type()) {
		v.Addr().Interface().(sealer).seal(p)
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			sealAll(v.Elem(), p)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			sealAll(v.Index(i), p)
		}
	case reflect.Map:
		if v.IsNil() {
			return
		}
		it := v.MapRange()
		for it.Next() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(it.Value())
			sealAll(e, p)
			v.SetMapIndex(it.Key(), e)
		}
	case reflect.Struct:
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			fv := v.Field(i)
			if !fv.CanSet() {
				continue // unexported: json did not decode into it (checkTags refused the embedded case)
			}
			sealAll(fv, policyOf(f.Tag.Get("phi"), p))
		}
	}
}

// policyOf turns a checked tag into a policy; no tag keeps the enclosing one.
func policyOf(tag string, outer Policy) Policy {
	switch tag {
	case "":
		return outer
	case "-":
		return nil
	}
	var sinks []Sink
	for _, s := range strings.Split(tag, ",") {
		sinks = append(sinks, Sink(strings.TrimSpace(s)))
	}
	return AllowOnly(sinks...)
}

var errSensitiveType = errors.New("phi: wrong JSON type for a Sensitive value")

// UnmarshalJSON decodes the value with no policy: it admits no sink until DecodeJSON
// seals it. So json.Unmarshal into a Sensitive (which phicheck reports outside trusted
// code anyway) cannot mint a value any sink will release. null leaves s unchanged.
func (s *Sensitive[T]) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		return nil
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return errSensitiveType // json's error can quote the value
	}
	*s = wrap(sealed[T]{v: v, unsealed: true})
	return nil
}

// seal applies p to a value UnmarshalJSON produced in this decode. A Sensitive that
// was already in the struct (unsealed is false) keeps its own policy, so DecodeJSON
// cannot relabel a value it did not decode.
func (s *Sensitive[T]) seal(p Policy) {
	if o := s.open(); o.unsealed {
		*s = wrap(sealed[T]{v: o.v, allow: p})
	}
}
