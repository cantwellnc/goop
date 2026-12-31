// Package bodyclean handles requests the way the adapters intend. phicheck reports
// nothing (exit 0). It also shows what PHI008 leaves alone: other uses of a field called
// Body, and request data that is not the body.
package bodyclean

import (
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

func Create(w http.ResponseWriter, r *http.Request) {
	p, err := fhir.FromRequest(w, r, fhir.Options{})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	sinklib.Log("patient stored", sinklib.Str("id", p.ID))
	w.WriteHeader(http.StatusCreated)
}

// Not the incoming request: a client-side response body and a test recorder's buffer.
func Upstream(resp *http.Response) ([]byte, error) { return io.ReadAll(resp.Body) }

func Recorded(rec *httptest.ResponseRecorder) string { return rec.Body.String() }

// Request data that is not the body.
func Meta(r *http.Request) (id, method string) { return r.PathValue("id"), r.Method }
