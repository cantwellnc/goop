// Package fhirhandler is what an app team's code looks like on top of ingest/fhir:
// an HTTP handler and a repository that only ever hold the adapter's Patient
// type. Nothing here calls io.ReadAll, touches r.Body, or builds a plain-string
// copy of a patient.
package fhirhandler

import (
	"encoding/json"
	"net/http"
	"sort"
	"sync"

	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Repo is an in-memory store. It keeps fhir.Patient as received, so persisted
// data stays Sensitive. (A database needs a sink that binds and scans
// Sensitive values; none exists yet, see docs/12-fhir-ingestion.md.)
// It is a concrete type on purpose: passing PHI to interface methods is reported.
type Repo struct {
	mu   sync.Mutex
	byID map[string]fhir.Patient
}

func NewRepo() *Repo { return &Repo{byID: map[string]fhir.Patient{}} }

func (r *Repo) Save(p fhir.Patient) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[p.ID] = p
}

func (r *Repo) Get(id string) (fhir.Patient, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.byID[id]
	return p, ok
}

// IDs lists stored ids (not PHI: the adapter restricts them to a safe shape).
func (r *Repo) IDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.byID))
	for id := range r.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

type Server struct{ Repo *Repo }

func (s *Server) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /patients", s.create)
	mux.HandleFunc("GET /patients/{id}", s.summary)
	return mux
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	p, err := fhir.FromRequest(w, r, fhir.Options{})
	if err != nil {
		// The adapter's errors are fixed text plus a schema path and offset, so
		// they may be logged and returned as they are.
		sinklib.Log("patient rejected", sinklib.Str("error", err.Error()))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.Repo.Save(p)
	// Only the log policy decides what appears for the name: it is withheld.
	if len(p.Names) > 0 {
		sinklib.Log("patient stored", sinklib.Str("id", p.ID), sinklib.Str("ward", p.Ward), sinklib.PHI("family", p.Names[0].Family))
	}
	w.WriteHeader(http.StatusCreated)
}

// summary returns non-PHI facts only. There is no response sink for PHI yet.
func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	p, ok := s.Repo.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	if mrn, ok := p.MRN(); ok {
		sinklib.Clinician("mrn", mrn) // clinician UI sink: real value
	}
	json.NewEncoder(w).Encode(map[string]any{"id": p.ID, "ward": p.Ward, "names": len(p.Names)})
}
