// Decoding into a PHI-bearing destination writes it and never outputs it, so
// json.Unmarshal and (*json.Decoder).Decode are allowed; encoding still is not.
package decode

import (
	"encoding/json"
	"io"

	"github.com/cantwellnc/goop/trusted/phi"
)

type P struct {
	ID string
	N  phi.Sensitive[string]
}

func un(b []byte) (P, error)             { var p P; err := json.Unmarshal(b, &p); return p, err }         // ok
func dec(r io.Reader) (P, error)         { var p P; err := json.NewDecoder(r).Decode(&p); return p, err } // ok
func generic[T any](b []byte) (T, error) { var t T; err := json.Unmarshal(b, &t); return t, err }         // ok
func enc(p P) ([]byte, error)            { return json.Marshal(p) }                                       // want PHI001
func encw(w io.Writer, p P) error        { return json.NewEncoder(w).Encode(p) }                          // want PHI001
