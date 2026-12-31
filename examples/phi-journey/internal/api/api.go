// Package api serves journeys over HTTP.
package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/audit"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/journey"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/phi"
)

const minTokenLength = 16

// Server serves the journey API.
type Server struct {
	Tracker    *journey.Tracker
	Audit      *audit.Logger
	Pseudonyms *phi.Pseudonymizer
	StaleAfter time.Duration // health fails if no poll succeeds for this long
}

type view struct {
	ID           string               `json:"id"`
	Patient      string               `json:"patient"`
	Stage        journey.Stage        `json:"stage"`
	Appointments []string             `json:"appointments"`
	Actions      []journey.Action     `json:"actions"`
	History      []journey.Transition `json:"history"`
}

// Handler returns the routes. token is the bearer token clients must present.
func (s *Server) Handler(token string) (http.Handler, error) {
	if len(token) < minTokenLength {
		return nil, errors.New("api: token is missing or too short")
	}
	want := sha256.Sum256([]byte(token))
	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			sum := sha256.Sum256([]byte(got))
			if !ok || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
				_ = s.Audit.Record(audit.Event{Actor: "unknown", Action: "api.auth", Outcome: "denied"})
				w.Header().Set("WWW-Authenticate", "Bearer")
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /journeys", auth(s.list))
	mux.HandleFunc("GET /journeys/{id}", auth(s.get))
	return mux, nil
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	if last := s.Tracker.Updated(); last.IsZero() || time.Since(last) > s.StaleAfter {
		http.Error(w, "stale", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ok\n"))
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	records := s.Tracker.List(journey.Stage(r.URL.Query().Get("stage")))
	views := make([]view, len(records))
	for i, rec := range records {
		views[i] = toView(rec)
	}
	s.release(w, "journey.list", records, views)
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.Tracker.Get(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.release(w, "journey.read", []journey.Record{rec}, toView(rec))
}

// toView is where patient references deliberately leave the service.
func toView(r journey.Record) view {
	return view{ID: r.ID, Patient: r.Patient.Reveal(), Stage: r.Stage,
		Appointments: r.Appointments, Actions: r.Actions, History: r.History}
}

// release audits the access before writing any PHI, and fails closed.
func (s *Server) release(w http.ResponseWriter, action string, records []journey.Record, body any) {
	seen := map[string]bool{}
	var patients []string
	for _, r := range records {
		if t := s.Pseudonyms.Token(r.Patient.Reveal()); !seen[t] {
			seen[t] = true
			patients = append(patients, t)
		}
	}
	err := s.Audit.Record(audit.Event{Actor: "api-client", Action: action, Outcome: "allowed",
		Patients: patients, Count: len(records)})
	if err != nil {
		http.Error(w, "audit unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}
