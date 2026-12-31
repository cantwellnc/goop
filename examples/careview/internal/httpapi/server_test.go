package httpapi_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"example.com/careview/internal/audit"
	"example.com/careview/internal/chart"
	"example.com/careview/internal/httpapi"
	"example.com/careview/internal/store"
	"github.com/cantwellnc/goop/trusted/phi"
)

const token = "test-token"

func TestMain(m *testing.M) {
	if err := phi.SetPseudonymKey(bytes.Repeat([]byte{7}, phi.MinPseudonymKeyLen)); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// syncBuf is a goroutine-safe buffer for the logs the server writes.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type env struct {
	h     http.Handler
	audit *syncBuf
	logs  *syncBuf
}

func newEnv(t *testing.T, repo store.PatientRepo) *env {
	t.Helper()
	if repo == nil {
		db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		t.Cleanup(func() { db.Close() })
		ctx := context.Background()
		if err := store.Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		if err := store.Seed(ctx, db); err != nil {
			t.Fatal(err)
		}
		repo = store.NewSQLRepo(db)
	}
	e := &env{audit: &syncBuf{}, logs: &syncBuf{}}
	srv := &httpapi.Server{
		Repo:   repo,
		Audit:  audit.NewTrail(e.audit),
		Log:    slog.New(slog.NewJSONHandler(e.logs, nil)),
		Tokens: httpapi.Tokens{token: "dr.adams"},
		Now:    func() time.Time { return time.Date(2026, 3, 1, 9, 30, 0, 0, time.UTC) },
	}
	e.h = srv.Handler()
	return e
}

func (e *env) do(t *testing.T, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func TestAuth(t *testing.T) {
	e := newEnv(t, nil)
	for _, h := range []string{"", "Bearer ", "Bearer nope", "Basic " + token} {
		req := httptest.NewRequest("GET", "/api/patients?ward=4N", nil)
		if h != "" {
			req.Header.Set("Authorization", h)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%q: status %d", h, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "nope") {
			t.Errorf("%q: token echoed: %s", h, rec.Body)
		}
	}
}

func TestChartPage(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do(t, "GET", "/patients/p1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	body := rec.Body.String()
	for _, want := range []string{"Ada Quill", "MRN-000101", "1950-02-11", "4N", "No notes yet."} {
		if !strings.Contains(body, want) {
			t.Errorf("chart lacks %q:\n%s", want, body)
		}
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content type %q", ct)
	}
	a := e.audit.String()
	if !strings.Contains(a, `"action":"chart.read"`) || !strings.Contains(a, `"actor":"dr.adams"`) {
		t.Errorf("audit: %s", a)
	}
	for _, bad := range []string{"Ada", "MRN-000101", "p1"} {
		if strings.Contains(a, bad) {
			t.Errorf("audit contains %q: %s", bad, a)
		}
		if strings.Contains(e.logs.String(), bad) {
			t.Errorf("request log contains %q: %s", bad, e.logs)
		}
	}
	if !strings.Contains(e.logs.String(), `"route":"GET /patients/{id}"`) {
		t.Errorf("request log: %s", e.logs)
	}
}

func TestChartNotFoundAndBadID(t *testing.T) {
	e := newEnv(t, nil)
	if rec := e.do(t, "GET", "/patients/p99", ""); rec.Code != http.StatusNotFound {
		t.Errorf("missing patient: %d", rec.Code)
	}
	rec := e.do(t, "GET", "/patients/MRN-000101", "")
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "MRN") {
		t.Errorf("bad id: %d %s", rec.Code, rec.Body)
	}
}

func TestListPatients(t *testing.T) {
	e := newEnv(t, nil)
	rec := e.do(t, "GET", "/api/patients?ward=4N", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var got []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["id"] != "p1" || got[0]["name"] != "Ada Quill" || got[1]["dob"] != "1971-09-30" {
		t.Errorf("list: %v", got)
	}
	if _, ok := got[0]["mrn"]; ok {
		t.Errorf("list exposes mrn: %v", got)
	}
	if n := strings.Count(e.audit.String(), `"action":"patient.list"`); n != 2 {
		t.Errorf("want 2 audit events, got %d", n)
	}
}

func TestListPatientsBadWard(t *testing.T) {
	e := newEnv(t, nil)
	for _, w := range []string{"", "Ada%20Quill", "MRN-000101", "%3Cscript%3E"} {
		rec := e.do(t, "GET", "/api/patients?ward="+w, "")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d", w, rec.Code)
		}
		b := rec.Body.String()
		if strings.Contains(b, "Ada") || strings.Contains(b, "MRN") || strings.Contains(b, "script") {
			t.Errorf("%q echoed: %s", w, b)
		}
	}
}

func TestNotesRoundTrip(t *testing.T) {
	e := newEnv(t, nil)
	note := `Pt reports <b>chest pain</b> & "nausea"; MRN-000101`
	body, _ := json.Marshal(map[string]string{"category": "progress", "text": note})
	rec := e.do(t, "POST", "/api/patients/p1/notes", string(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	rec = e.do(t, "GET", "/api/patients/p1/notes", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	var notes []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &notes); err != nil {
		t.Fatal(err)
	}
	if len(notes) != 1 || notes[0]["text"] != note || notes[0]["author"] != "dr.adams" ||
		notes[0]["created_at"] != "2026-03-01T09:30:00Z" {
		t.Fatalf("notes: %v", notes)
	}
	page := e.do(t, "GET", "/patients/p1", "").Body.String()
	if strings.Contains(page, "<b>") || !strings.Contains(page, "&lt;b&gt;chest pain&lt;/b&gt;") {
		t.Errorf("note not escaped on chart:\n%s", page)
	}
	a := e.audit.String()
	if !strings.Contains(a, `"action":"note.write"`) || !strings.Contains(a, `"action":"note.read"`) {
		t.Errorf("audit: %s", a)
	}
	if strings.Contains(a, "chest") || strings.Contains(e.logs.String(), "chest") {
		t.Errorf("note text in audit or logs")
	}
}

func TestNoteValidation(t *testing.T) {
	e := newEnv(t, nil)
	secret := "Pt disclosed HIV status"
	cases := []struct {
		name, body string
		status     int
	}{
		{"empty text", `{"category":"progress","text":""}`, 400},
		{"missing text", `{"category":"progress"}`, 400},
		{"bad category", fmt.Sprintf(`{"category":%q,"text":%q}`, secret, secret), 400},
		{"not json", secret, 400},
		{"wrong type", `{"category":"progress","text":["` + secret + `"]}`, 400},
		{"too large", `{"category":"progress","text":"` + secret + strings.Repeat("x", 20<<10) + `"}`, 413},
	}
	for _, c := range cases {
		rec := e.do(t, "POST", "/api/patients/p1/notes", c.body)
		if rec.Code != c.status {
			t.Errorf("%s: status %d, want %d: %s", c.name, rec.Code, c.status, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "HIV") {
			t.Errorf("%s: input echoed: %s", c.name, rec.Body)
		}
	}
	if strings.Contains(e.logs.String(), "HIV") {
		t.Errorf("input in logs: %s", e.logs)
	}
	if rec := e.do(t, "GET", "/api/patients/p1/notes", ""); strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Errorf("rejected notes were stored: %s", rec.Body)
	}
}

// failingRepo is a PatientRepo double: the DI seam the handlers are written against.
type failingRepo struct{ err error }

func (f failingRepo) Patient(context.Context, string) (chart.Patient, error) {
	return chart.Patient{ID: "p1", Ward: "4N", Name: phi.New("Ada Quill", "", nil)}, nil
}
func (f failingRepo) ByWard(context.Context, string) ([]chart.Patient, error) { return nil, f.err }
func (f failingRepo) AddNote(context.Context, chart.Note) error               { return f.err }
func (f failingRepo) Notes(context.Context, string) ([]chart.Note, error)     { return nil, f.err }

func TestRepoFailure(t *testing.T) {
	e := newEnv(t, failingRepo{err: errors.New("disk on fire")})
	for _, c := range []struct{ method, target, body string }{
		{"GET", "/api/patients?ward=4N", ""},
		{"GET", "/patients/p1", ""},
		{"POST", "/api/patients/p1/notes", `{"category":"progress","text":"x"}`},
		{"GET", "/api/patients/p1/notes", ""},
	} {
		rec := e.do(t, c.method, c.target, c.body)
		if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), `"internal error"`) {
			t.Errorf("%s %s: %d %s", c.method, c.target, rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "fire") {
			t.Errorf("%s %s: error text sent to client", c.method, c.target)
		}
	}
}
