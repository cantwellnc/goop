// Package rawbody is the version a developer writes without the adapter. Before PHI008
// phicheck accepted it (exit 0: the body is []byte, not Sensitive); now it reports it.
package rawbody

import (
	"io"
	"log"
	"net/http"
)

func Create(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body) // want PHI008
	log.Printf("received patient: %s", string(body))
	w.WriteHeader(http.StatusCreated)
}
