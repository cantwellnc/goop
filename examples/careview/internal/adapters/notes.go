// Package adapters is careview's ingestion code (listed in phicheck.json): it reads
// request bodies and seals their PHI fields. Its errors are fixed sentinels and never
// quote the body.
package adapters

import (
	"errors"
	"io"
	"net/http"

	"goop/trusted/phi"
)

// MaxNoteBytes caps a note request body. It is also the only length check on the
// note text, which is sealed as soon as it is decoded.
const MaxNoteBytes = 16 << 10

var (
	ErrTooLarge  = errors.New("note body too large")
	ErrRead      = errors.New("could not read note body")
	ErrMalformed = errors.New("note body is not valid JSON")
	ErrEmptyNote = errors.New("note text is required")
)

// NoteRequest is the body of POST /api/patients/{id}/notes. The note text is shown on
// the chart page, stored, and returned by the notes API.
type NoteRequest struct {
	Category string                `json:"category"`
	Text     phi.Sensitive[string] `json:"text" phi:"clinician-ui,database,api-response"`
}

// DecodeNote reads and decodes a note request body.
func DecodeNote(w http.ResponseWriter, r *http.Request) (NoteRequest, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxNoteBytes))
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return NoteRequest{}, ErrTooLarge
		}
		return NoteRequest{}, ErrRead
	}
	var in NoteRequest
	if err := phi.DecodeJSON(body, &in); err != nil {
		return NoteRequest{}, ErrMalformed
	}
	if phi.Equal(in.Text, phi.Sensitive[string]{}) {
		return NoteRequest{}, ErrEmptyNote
	}
	return in, nil
}
