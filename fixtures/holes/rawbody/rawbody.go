// Package rawbody reads the request body without the ingestion adapter. Every body is
// plain bytes or a plain map, so before PHI008 phicheck reported nothing here (exit 0).
// Each spelling below is now reported.
package rawbody

import (
	"bufio"
	"encoding/json"
	"io"
	"io/ioutil"
	"log"
	"net/http"
	"net/http/httputil"
)

func ReadAll(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body) // want PHI008
	log.Printf("received patient: %s", string(body))
}

func Ioutil(w http.ResponseWriter, r *http.Request) {
	body, _ := ioutil.ReadAll(r.Body) // want PHI008
	log.Printf("received patient: %s", body) // want PHI010
}

func Scanner(w http.ResponseWriter, r *http.Request) {
	s := bufio.NewScanner(r.Body) // want PHI008
	for s.Scan() {
		log.Print(s.Text())
	}
}

func Decoder(w http.ResponseWriter, r *http.Request) {
	var m map[string]any
	_ = json.NewDecoder(r.Body).Decode(&m) // want PHI008
	log.Printf("received %v", m)
}

func Limited(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20)) // want PHI008
	log.Printf("%s", body) // want PHI010
}

// A wrapper that embeds *http.Request promotes Body.
type wrapped struct{ *http.Request }

func (w wrapped) Raw() ([]byte, error) { return io.ReadAll(w.Body) } // want PHI008

func Dump(w http.ResponseWriter, r *http.Request) {
	b, _ := httputil.DumpRequest(r, true) // want PHI008
	log.Printf("%s", b) // want PHI010
}

func Form(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseMultipartForm(1 << 20)         // want PHI008
	log.Printf("%v", r.PostFormValue("name")) // want PHI008
	mr, _ := r.MultipartReader()              // want PHI008
	_ = mr
}
