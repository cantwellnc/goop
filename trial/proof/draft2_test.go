package proof

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/trial/draft2/api"
	"github.com/cantwellnc/goop/trial/draft2/jobs"
	"github.com/cantwellnc/goop/trial/draft2/repo"
	"github.com/cantwellnc/goop/trial/fakedb"
	"github.com/cantwellnc/goop/trial/patient"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type quiet2 struct{}

func (quiet2) Remind(context.Context, patient.Patient) error { return nil }

// draft2 over the SQL repository: nothing sensitive reaches stdout, the log package,
// error responses or the failing-write path, and the responses carry what the policies admit.
func TestDraft2EndToEnd(t *testing.T) {
	var bodies, codes []string
	out := capture(t, func() {
		store := repo.OnDB(fakedb.Open())
		h := (&api.Server{Repo: store}).Routes()
		do := func(method, path, body string) {
			var req *http.Request
			if body == "" {
				req = httptest.NewRequest(method, path, nil)
			} else {
				req = httptest.NewRequest(method, path, strings.NewReader(body))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			bodies = append(bodies, w.Body.String())
			codes = append(codes, http.StatusText(w.Code))
		}
		do("POST", "/patients", resource(rec.BirthDate))               // 0 created
		do("GET", "/patients/p-1", "")                                 // 1 json
		do("GET", "/patients/p-1/page", "")                            // 2 html
		do("POST", "/patients", resource(rec.BirthDate))               // 3 duplicate: driver echoes the row
		do("POST", "/patients", resource("03/02/1901"))                // 4 bad date
		do("POST", "/patients", `{"resourceType":"Patient",`+rec.Name) // 5 malformed
		job := &jobs.Reminders{Repo: store, Notify: quiet2{}, Wards: []string{"4W"}}
		if err := job.Once(context.Background()); err != nil {
			t.Error(err)
		}
	})
	t.Log(codes)
	wantClean(t, "stdout", out)
	for i, b := range bodies {
		for _, s := range []string{rec.BirthDate, rec.Phone, "03/02/1901"} {
			if strings.Contains(b, s) {
				t.Errorf("response %d contains %q: %s", i, s, b)
			}
		}
		if i >= 3 {
			wantClean(t, "error response", b)
		}
	}
	// The policy table admits name, mrn and diagnosis to API responses.
	for _, s := range []string{rec.Name, rec.MRN, rec.Diagnosis} {
		if !strings.Contains(bodies[1], s) || !strings.Contains(bodies[2], s) {
			t.Errorf("expected %q in JSON and HTML responses", s)
		}
	}
	if codes[3] != "Internal Server Error" {
		t.Errorf("duplicate save: %v", codes[3])
	}
}

// ingest/fhir does not fit this service. Its schema rejects the trial's resource shape
// (an `extension` array carries ward and diagnosis), and a conforming resource is sealed
// for the clinician UI only, so the database sink refuses to store it.
func TestFHIRDoesNotFitTrialService(t *testing.T) {
	_, err := fhir.Read(strings.NewReader(resource(rec.BirthDate)), fhir.Options{})
	if err == nil {
		t.Fatal("expected the trial resource (with extension) to be rejected")
	}
	t.Log("trial resource:", err)

	p, err := fhir.Read(strings.NewReader(`{"resourceType":"Patient","id":"p-1","ward":"4W",`+
		`"name":[{"text":"Synthetic Person"}],"birthDate":"1901-02-03"}`), fhir.Options{})
	if err != nil {
		t.Fatal(err)
	}
	db := sinklib.OnDB(fakedb.Open())
	_, err = db.Exec(context.Background(), `INSERT INTO patients (id, ward, mrn, name, birth_date, phone, diagnosis) VALUES (?,?,?,?,?,?,?)`,
		sinklib.ArgString(p.ID), sinklib.ArgString(p.Ward), sinklib.ArgString(""),
		sinklib.ArgPHI(p.Names[0].Text), sinklib.ArgPHI(p.BirthDate), sinklib.ArgString(""), sinklib.ArgString(""))
	var den *sinklib.DeniedError
	if !errors.As(err, &den) {
		t.Fatalf("expected DeniedError, got %v", err)
	}
	wantClean(t, "denied error", err.Error())
}
