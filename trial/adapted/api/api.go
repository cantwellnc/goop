// Package api is the HTTP layer after making phicheck pass.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net/http"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/adapted/repo"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type ctxKey struct{}

type Server struct {
	Repo repo.Repository
	Log  *slog.Logger
}

var page = template.Must(template.New("p").Parse(`<h1>{{.Name}}</h1><p>{{.Diagnosis}}</p><p>MRN {{.MRN}}</p>`))

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /patients", s.create)
	mux.Handle("GET /patients/{id}", s.withPatient(http.HandlerFunc(s.get)))
	mux.Handle("GET /patients/{id}/page", s.withPatient(http.HandlerFunc(s.render)))
	mux.Handle("GET /healthz", s)
	return mux
}

func (s *Server) ServeHTTP(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }

func (s *Server) withPatient(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec, err := s.Repo.Get(r.Context(), r.PathValue("id"))
		if err != nil {
			s.fail(w, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, rec)))
	})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	rec, err := trialingest.Decode(r.Body)
	if err != nil {
		s.Log.Warn("rejected patient resource", "err", err)
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := s.Repo.Save(r.Context(), rec); err != nil {
		s.fail(w, err)
		return
	}
	p := trialingest.Wrap(rec)
	s.Log.Info("patient admitted", "id", p.ID, "ward", p.Ward)
	sinklib.Log("patient admitted", sinklib.Str("ward", p.Ward), sinklib.PHI("name", p.Name))
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"id": p.ID})
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	rec, ok := r.Context().Value(ctxKey{}).(trialingest.Record)
	if !ok {
		s.fail(w, errors.New("no patient in context"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(rec); err != nil {
		s.fail(w, err)
	}
}

func (s *Server) render(w http.ResponseWriter, r *http.Request) {
	rec, ok := r.Context().Value(ctxKey{}).(trialingest.Record)
	if !ok {
		s.fail(w, errors.New("no patient in context"))
		return
	}
	if err := page.Execute(w, rec); err != nil {
		s.fail(w, err)
	}
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	if errors.Is(err, repo.ErrNotFound) {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.Log.Error("request failed", "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
