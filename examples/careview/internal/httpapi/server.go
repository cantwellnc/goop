// Package httpapi is careview's HTTP layer: the chart page, the patient list and the
// notes API. PHI leaves only through sinklib's response sinks.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"example.com/careview/internal/adapters"
	"example.com/careview/internal/audit"
	"example.com/careview/internal/chart"
	"example.com/careview/internal/store"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Server holds the handlers' dependencies.
type Server struct {
	Repo   store.PatientRepo
	Audit  *audit.Trail
	Log    *slog.Logger
	Tokens Tokens
	Now    func() time.Time
}

var (
	idPattern   = regexp.MustCompile(`^p[0-9a-z]{1,31}$`)
	wardPattern = regexp.MustCompile(`^[A-Z0-9]{1,8}$`)
)

// Handler returns the service's routes, with request logging around all of them and
// bearer auth on each.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	route := func(pattern string, h http.HandlerFunc) {
		mux.Handle(pattern, requireBearer(s.Tokens, h))
	}
	route("GET /patients/{id}", s.chartPage)
	route("GET /api/patients", s.listPatients)
	route("POST /api/patients/{id}/notes", s.addNote)
	route("GET /api/patients/{id}/notes", s.listNotes)
	return logRequests(s.Log, mux)
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// writeError sends {"error": msg}. msg is a fixed text chosen by the handler, never
// request input.
func writeError(w http.ResponseWriter, status int, msg string) {
	_, _ = sinklib.WriteJSON(w, status, sinklib.JSONStr("error", msg))
}

// patientFor loads the patient named by the {id} path value, writing the error
// response itself when it cannot.
func (s *Server) patientFor(w http.ResponseWriter, r *http.Request) (chart.Patient, bool) {
	id := r.PathValue("id")
	if !idPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid patient id")
		return chart.Patient{}, false
	}
	p, err := s.Repo.Patient(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such patient")
		return chart.Patient{}, false
	}
	if err != nil {
		s.fail(r.Context(), w, "load patient", err)
		return chart.Patient{}, false
	}
	return p, true
}

// fail logs an internal error and answers 500. Errors from the store come from
// sinklib and sqlrow, which strip driver text.
func (s *Server) fail(ctx context.Context, w http.ResponseWriter, op string, err error) {
	s.Log.ErrorContext(ctx, "internal error", "op", op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func (s *Server) withheld(ctx context.Context, op string, fields sinklib.Withheld) {
	if len(fields) > 0 {
		s.Log.WarnContext(ctx, "fields withheld from response", "op", op, "fields", strings.Join(fields, ","))
	}
}

func (s *Server) audit(ctx context.Context, action string, p chart.Patient) {
	if err := s.Audit.Record(actor(ctx), action, p.MRN); err != nil {
		s.Log.ErrorContext(ctx, "audit failed", "action", action, "err", err)
	}
}

// GET /patients/{id}: the chart page.
func (s *Server) chartPage(w http.ResponseWriter, r *http.Request) {
	p, ok := s.patientFor(w, r)
	if !ok {
		return
	}
	notes, err := s.Repo.Notes(r.Context(), p.ID)
	if err != nil {
		s.fail(r.Context(), w, "load notes", err)
		return
	}
	s.audit(r.Context(), "chart.read", p)
	items := []sinklib.HTMLItem{
		sinklib.HTMLPHIRow("Name", p.Name),
		sinklib.HTMLPHIRow("MRN", p.MRN),
		sinklib.HTMLPHIRow("Date of birth", p.DOB),
		sinklib.HTMLRow("Ward", p.Ward),
		sinklib.HTMLHeading("Notes"),
	}
	if len(notes) == 0 {
		items = append(items, sinklib.HTMLText("No notes yet."))
	}
	for _, n := range notes {
		items = append(items,
			sinklib.HTMLRow("Note", n.Category+" by "+n.Author+", "+n.CreatedAt.Format(time.RFC3339)),
			sinklib.HTMLPHIText(n.Text))
	}
	wh, err := sinklib.WriteHTML(w, http.StatusOK, "Patient chart", items...)
	if err != nil {
		s.Log.ErrorContext(r.Context(), "write chart", "err", err)
	}
	s.withheld(r.Context(), "chart", wh)
}

func patientJSON(p chart.Patient) sinklib.JSONValue {
	return sinklib.ValObj(
		sinklib.JSONStr("id", p.ID),
		sinklib.JSONStr("ward", p.Ward),
		sinklib.JSONPHI("name", p.Name),
		sinklib.JSONPHI("dob", p.DOB),
	)
}

// GET /api/patients?ward=...: the ward's patients.
func (s *Server) listPatients(w http.ResponseWriter, r *http.Request) {
	ward := r.URL.Query().Get("ward")
	if !wardPattern.MatchString(ward) {
		writeError(w, http.StatusBadRequest, "ward must be 1-8 upper-case letters or digits")
		return
	}
	ps, err := s.Repo.ByWard(r.Context(), ward)
	if err != nil {
		s.fail(r.Context(), w, "list patients", err)
		return
	}
	vals := make([]sinklib.JSONValue, 0, len(ps))
	for _, p := range ps {
		s.audit(r.Context(), "patient.list", p)
		vals = append(vals, patientJSON(p))
	}
	wh, err := sinklib.WriteJSONValue(w, http.StatusOK, sinklib.ValArr(vals...))
	if err != nil {
		s.Log.ErrorContext(r.Context(), "write patient list", "err", err)
	}
	s.withheld(r.Context(), "list", wh)
}

func newID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "n" + hex.EncodeToString(b[:])
}

// POST /api/patients/{id}/notes: add a note.
func (s *Server) addNote(w http.ResponseWriter, r *http.Request) {
	p, ok := s.patientFor(w, r)
	if !ok {
		return
	}
	in, err := adapters.DecodeNote(w, r)
	switch {
	case errors.Is(err, adapters.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !chart.Categories[in.Category] {
		writeError(w, http.StatusBadRequest, "category must be progress, nursing or discharge")
		return
	}
	n := chart.Note{
		ID:        newID(),
		PatientID: p.ID,
		Author:    actor(r.Context()),
		Category:  in.Category,
		Text:      in.Text,
		CreatedAt: s.now().UTC(),
	}
	if err := s.Repo.AddNote(r.Context(), n); err != nil {
		s.fail(r.Context(), w, "add note", err)
		return
	}
	s.audit(r.Context(), "note.write", p)
	_, _ = sinklib.WriteJSON(w, http.StatusCreated, sinklib.JSONStr("id", n.ID))
}

// GET /api/patients/{id}/notes: the patient's notes, oldest first.
func (s *Server) listNotes(w http.ResponseWriter, r *http.Request) {
	p, ok := s.patientFor(w, r)
	if !ok {
		return
	}
	notes, err := s.Repo.Notes(r.Context(), p.ID)
	if err != nil {
		s.fail(r.Context(), w, "load notes", err)
		return
	}
	s.audit(r.Context(), "note.read", p)
	vals := make([]sinklib.JSONValue, 0, len(notes))
	for _, n := range notes {
		vals = append(vals, sinklib.ValObj(
			sinklib.JSONStr("id", n.ID),
			sinklib.JSONStr("author", n.Author),
			sinklib.JSONStr("category", n.Category),
			sinklib.JSONStr("created_at", n.CreatedAt.Format(time.RFC3339)),
			sinklib.JSONPHI("text", n.Text),
		))
	}
	wh, err := sinklib.WriteJSONValue(w, http.StatusOK, sinklib.ValArr(vals...))
	if err != nil {
		s.Log.ErrorContext(r.Context(), "write notes", "err", err)
	}
	s.withheld(r.Context(), "notes", wh)
}
