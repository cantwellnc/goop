// Package rawbody is the version a developer writes without the adapter. It is
// here to show that phicheck accepts it: the body is []byte, not Sensitive.
package rawbody

import (
	"io"
	"log"
	"net/http"
)

func Create(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	log.Printf("received patient: %s", string(body))
	w.WriteHeader(http.StatusCreated)
}
