// Package proof runs the draft service and every miss with synthetic data and
// checks what actually comes out.
package proof

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trial/draft/api"
	"github.com/cantwellnc/goop/trial/draft/jobs"
	"github.com/cantwellnc/goop/trial/draft/repo"
	"github.com/cantwellnc/goop/trial/fakedb"
	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/misses/clinicianstdout"
	"github.com/cantwellnc/goop/trial/misses/driverecho"
	"github.com/cantwellnc/goop/trial/misses/genericcache"
	"github.com/cantwellnc/goop/trial/misses/genericerase"
	"github.com/cantwellnc/goop/trial/misses/generichelper"
	"github.com/cantwellnc/goop/trial/misses/parseerror"
	"github.com/cantwellnc/goop/trial/misses/rawbody"
	"github.com/cantwellnc/goop/trial/misses/rawrecord"
	"github.com/cantwellnc/goop/trial/misses/sqlscan"
	"github.com/cantwellnc/goop/trial/patient"

	adapted "github.com/cantwellnc/goop/trial/adapted/repo"
)

var rec = trialingest.Record{
	ID: "p-1", Ward: "4W", MRN: "SYN-MRN-0001", Name: "Synthetic Person",
	BirthDate: "1901-02-03", Phone: "555-0100", Diagnosis: "synthetic-condition",
}

var secrets = []string{rec.MRN, rec.Name, rec.BirthDate, rec.Phone, rec.Diagnosis}

func resource(birthDate string) string {
	return `{"resourceType":"Patient","id":"p-1","identifier":[{"value":"SYN-MRN-0001"}],` +
		`"name":[{"text":"Synthetic Person"}],"birthDate":"` + birthDate + `",` +
		`"telecom":[{"value":"555-0100"}],"extension":[{"url":"ward","valueString":"4W"},` +
		`{"url":"diagnosis","valueString":"synthetic-condition"}]}`
}

// capture returns everything written to stdout, the log package and slog's default.
func capture(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	out := make(chan string)
	go func() { b, _ := io.ReadAll(r); out <- string(b) }()
	oldOut, oldLog := os.Stdout, log.Writer()
	os.Stdout = w
	log.SetOutput(w)
	defer func() { os.Stdout = oldOut; log.SetOutput(oldLog) }()
	f()
	w.Close()
	return <-out
}

func wantLeak(t *testing.T, out, secret string) {
	t.Helper()
	if !strings.Contains(out, secret) {
		t.Errorf("expected %q to escape, got: %s", secret, out)
	}
	t.Log(strings.TrimSpace(out))
}

func wantClean(t *testing.T, what, out string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(out, s) {
			t.Errorf("%s contains %q: %s", what, s, out)
		}
	}
}

func TestMisses(t *testing.T) {
	ctx := context.Background()
	db := fakedb.Open()
	store := &adapted.SQL{DB: db}
	if err := store.Save(ctx, rec); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		secret string
		leak   func()
	}{
		"rawrecord": {rec.Name, func() { rawrecord.Leak(rec) }},
		"rawbody":   {rec.Name, func() { rawbody.Leak(strings.NewReader(resource(rec.BirthDate))) }},
		// a birth date in the wrong format
		"parseerror": {"03/02/1901", func() { parseerror.Leak(strings.NewReader(resource("03/02/1901"))) }},
		"sqlscan":    {rec.Name, func() { sqlscan.Leak(ctx, db, rec.ID) }},
		"driverecho": {rec.Diagnosis, func() { driverecho.Leak(ctx, store, rec) }},
	} {
		t.Run(name, func(t *testing.T) { wantLeak(t, capture(t, c.leak), c.secret) })
	}
}

// The generic misses (generichelper, genericcache, genericerase) no longer escape at run
// time: Sensitive keeps its value in a closure, so fmt's reflection over unexported
// fields prints a func pointer (docs/16-library-api.md). The checker reports them anyway.
func TestGenericMissesNoLongerLeak(t *testing.T) {
	p := trialingest.Wrap(rec)
	for name, leak := range map[string]func(){
		"generichelper": func() { generichelper.Leak(p) },
		"genericcache":  func() { genericcache.Leak(p) },
		"genericerase":  func() { genericerase.Leak(p) },
	} {
		t.Run(name, func(t *testing.T) { wantClean(t, "stdout", capture(t, leak)) })
	}
}

// The clinicianstdout miss no longer escapes at run time: sinklib.Clinician was moved off
// stdout (docs/11-http-sinks.md). The checker still reports nothing for the package (it never did).
// With no ClinicianUI registered the value is dropped.
func TestClinicianStdoutNoLongerLeaks(t *testing.T) {
	out := capture(t, func() { clinicianstdout.Leak(trialingest.Wrap(rec)) })
	wantClean(t, "stdout", out)
	t.Log(strings.TrimSpace(out))
}

type quietNotifier struct{}

func (quietNotifier) Remind(context.Context, patient.Patient) error { return nil }

// The draft has 37 diagnostics. None of them is a value that escapes at run time.
func TestDraftDiagnosticsDoNotLeak(t *testing.T) {
	var logs bytes.Buffer
	var bodies []string
	out := capture(t, func() {
		logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
		old := slog.Default()
		slog.SetDefault(logger)
		defer slog.SetDefault(old)
		store := repo.NewMemory()
		h := (&api.Server{Repo: store, Log: logger}).Routes()
		for _, req := range []*http.Request{
			httptest.NewRequest("POST", "/patients", strings.NewReader(resource(rec.BirthDate))),
			httptest.NewRequest("GET", "/patients/p-1", nil),
			httptest.NewRequest("GET", "/patients/p-1/page", nil),
		} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			bodies = append(bodies, w.Body.String())
		}
		job := &jobs.Reminders{Repo: store, Notify: quietNotifier{}, Wards: []string{"4W"}}
		if err := job.Once(context.Background()); err != nil {
			t.Error(err)
		}
	})
	wantClean(t, "stdout", out)
	wantClean(t, "slog", logs.String())
	for _, b := range bodies {
		wantClean(t, "response", b)
	}
	// Safe, but the clinician gets placeholders.
	t.Log(bodies)
}

// database/sql cannot bind or scan a Sensitive, so the draft repository never worked.
func TestDraftSQLFailsAtRunTime(t *testing.T) {
	s := &repo.SQL{DB: fakedb.Open()}
	err := s.Save(context.Background(), trialingest.Wrap(rec))
	if err == nil || !strings.Contains(err.Error(), "unsupported type") {
		t.Fatalf("got %v", err)
	}
	wantClean(t, "error", err.Error())
}

func encode[T any](v []T) ([]byte, error) { return json.Marshal(v) }

// Not a leak: moving json.Marshal into a generic helper silences the checker and
// silently stores placeholders.
func TestGenericMarshalLosesData(t *testing.T) {
	b, err := encode([]patient.Patient{trialingest.Wrap(rec)})
	if err != nil || !strings.Contains(string(b), `"Name":"[PHI]"`) {
		t.Fatalf("%s %v", b, err)
	}
}
