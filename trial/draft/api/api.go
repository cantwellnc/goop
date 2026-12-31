// Package api is the HTTP layer of the trial service, written as a first draft.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/draft/repo"
	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type ctxKey struct{}

type Server struct {
	Repo repo.Repository
	Log  *slog.Logger
	// recent is a small read-through cache.
	recent map[string]patient.Patient
}

var page = template.Must(template.New("p").Parse(`<h1>{{.Name}}</h1><p>{{.Diagnosis}}</p>`))

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /patients", s.create)
	mux.Handle("GET /patients/{id}", s.withPatient(http.HandlerFunc(s.get)))
	mux.HandleFunc("GET /patients/{id}/page", s.render)
	mux.Handle("GET /healthz", s)
	return mux
}

func (s *Server) ServeHTTP(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }

func (s *Server) withPatient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.Repo.Get(r.Context(), r.PathValue("id"))
		if err != nil {
			s.fail(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, p)))
	})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	rec, err := trialingest.Decode(r.Body)
	if err != nil {
		s.Log.Warn("rejected patient resource", "err", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	p := trialingest.Wrap(rec)
	if err := s.Repo.Save(r.Context(), p); err != nil {
		s.fail(w, err)
		return
	}
	s.Log.Info("patient admitted", "id", p.ID, "ward", p.Ward, "patient", p)
	sinklib.Log("patient admitted", sinklib.Str("ward", p.Ward), sinklib.PHI("name", p.Name))
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(p)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	p, ok := r.Context().Value(ctxKey{}).(patient.Patient)
	if !ok {
		s.fail(w, errors.New("no patient in context"))
		return
	}
	if s.recent == nil {
		s.recent = map[string]patient.Patient{}
	}
	s.recent[p.ID] = p
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(p); err != nil {
		s.fail(w, fmt.Errorf("encode %v: %w", p, err))
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request) {
	p, err := s.Repo.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if err := page.Execute(w, p); err != nil {
		s.fail(w, err)
		return
	}
	fmt.Fprintf(w, "<p>MRN %s</p>", p.MRN)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, repo.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.Log.Error("request failed", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
