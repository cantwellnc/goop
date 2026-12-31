// Package api is the HTTP layer of the trial service, rewritten onto the response sinks.
package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/cantwellnc/goop/trial/ingest/trial2"
	"github.com/cantwellnc/goop/trial/draft2/repo"
	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type ctxKey struct{}

type Server struct {
	Repo repo.Repository
	// recent is a small read-through cache.
	recent map[string]patient.Patient
}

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

func jsonBody(p patient.Patient) []sinklib.JSONField {
	return []sinklib.JSONField{
		sinklib.JSONStr("id", p.ID),
		sinklib.JSONStr("ward", p.Ward),
		sinklib.JSONPHI("mrn", p.MRN),
		sinklib.JSONPHI("name", p.Name),
		sinklib.JSONPHI("birthDate", p.BirthDate),
		sinklib.JSONPHI("phone", p.Phone),
		sinklib.JSONPHI("diagnosis", p.Diagnosis),
	}
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	p, err := trial2.Decode(r.Body)
	if err != nil {
		// Static errors only: safe to log and to return.
		sinklib.Log("rejected patient resource", sinklib.Str("err", err.Error()))
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Repo.Save(r.Context(), p); err != nil {
		s.fail(w, err)
		return
	}
	sinklib.Log("patient admitted", sinklib.Str("id", p.ID), sinklib.Str("ward", p.Ward))
	if _, err := sinklib.WriteJSON(w, http.StatusCreated, jsonBody(p)...); err != nil {
		sinklib.Log("response failed", sinklib.Str("id", p.ID))
	}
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
	if _, err := sinklib.WriteJSON(w, http.StatusOK, jsonBody(p)...); err != nil {
		sinklib.Log("response failed", sinklib.Str("id", p.ID))
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request) {
	p, err := s.Repo.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := sinklib.WriteHTML(w, http.StatusOK, "Patient",
		sinklib.HTMLHeading("Patient"),
		sinklib.HTMLPHIRow("Name", p.Name),
		sinklib.HTMLPHIRow("Diagnosis", p.Diagnosis),
		sinklib.HTMLPHIRow("MRN", p.MRN)); err != nil {
		sinklib.Log("response failed", sinklib.Str("id", p.ID))
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, repo.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	// Errors reaching here come from sinklib/sqlrow (sanitized) or are static.
	sinklib.Log("request failed", sinklib.Str("err", err.Error()))
	http.Error(w, "internal error", http.StatusInternalServerError)
}
