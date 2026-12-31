// Package api serves journeys over HTTP.
package api

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/audit"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/journey"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

const minTokenLength = 16

// Server serves the journey API.
type Server struct {
	Tracker    *journey.Tracker
	Audit      *audit.Logger
	StaleAfter time.Duration // health fails if no poll succeeds for this long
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
	views := make([]sinklib.JSONValue, len(records))
	for i, rec := range records {
		views[i] = toView(rec)
	}
	s.release(w, "journey.list", records, sinklib.ValArr(views...))
}

func (s *Server) get(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.Tracker.Get(r.PathValue("id"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	s.release(w, "journey.read", []journey.Record{rec}, toView(rec))
}

// toView is where patient references deliberately leave the service: their
// policy admits phi.SinkAPIResponse.
func toView(r journey.Record) sinklib.JSONValue {
	actions := make([]sinklib.JSONValue, len(r.Actions))
	for i, a := range r.Actions {
		actions[i] = sinklib.ValObj(sinklib.JSONStr("kind", string(a.Kind)), sinklib.JSONStr("ref", a.Ref))
	}
	history := make([]sinklib.JSONValue, len(r.History))
	for i, h := range r.History {
		var fs []sinklib.JSONField
		if h.From != "" { // omitempty
			fs = append(fs, sinklib.JSONStr("from", string(h.From)))
		}
		fs = append(fs, sinklib.JSONStr("to", string(h.To)), sinklib.JSONStr("observed_at", h.At.Format(time.RFC3339Nano)))
		history[i] = sinklib.ValObj(fs...)
	}
	return sinklib.ValObj(
		sinklib.JSONStr("id", r.ID),
		sinklib.JSONPHI("patient", r.Patient),
		sinklib.JSONStr("stage", string(r.Stage)),
		sinklib.JSONVal("appointments", sinklib.ValStrs(r.Appointments...)),
		sinklib.JSONVal("actions", sinklib.ValArr(actions...)),
		sinklib.JSONVal("history", sinklib.ValArr(history...)),
	)
}

// release audits the access before writing any PHI, and fails closed.
func (s *Server) release(w http.ResponseWriter, action string, records []journey.Record, body sinklib.JSONValue) {
	seen := map[string]bool{}
	var patients []string
	for _, r := range records {
		t, err := phi.Pseudonym(r.Patient)
		if err != nil {
			http.Error(w, "audit unavailable", http.StatusInternalServerError)
			return
		}
		if !seen[t] {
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
	_, _ = sinklib.WriteJSONValue(w, http.StatusOK, body)
}
