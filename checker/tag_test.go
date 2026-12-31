package checker

import "testing"

// Expected values are what reflect.StructTag.Lookup returns (reflect is PHI004 here).
func TestTagLookup(t *testing.T) {
	for tag, want := range map[string]struct {
		v  string
		ok bool
	}{
		`json:"a" phi:"served"`: {"served", true},
		`phi:"-"`:               {"-", true},
		`json:"a,omitempty"  phi:"clinician-ui,api-response"`: {"clinician-ui,api-response", true},
		`json:"a"`:                 {"", false},
		``:                         {"", false},
		`phi:"x\"y"`:               {`x"y`, true},
		`bad`:                      {"", false},
		`phi:served`:               {"", false},
		`x:"1" phi:"stored" y:"2"`: {"stored", true},
	} {
		if v, ok := tagLookup(tag, "phi"); v != want.v || ok != want.ok {
			t.Errorf("%q: got (%q,%v), want (%q,%v)", tag, v, ok, want.v, want.ok)
		}
	}
}
