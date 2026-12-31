package fhir

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

type capture struct{ lines []string }

func (c *capture) WriteLog(line string) error { c.lines = append(c.lines, line); return nil }
func (c *capture) Show(label, value string) error {
	c.lines = append(c.lines, label+"="+value)
	return nil
}
func (c *capture) has(s string) bool { return strings.Contains(strings.Join(c.lines, "\n"), s) }

var logged, shown capture

func TestMain(m *testing.M) {
	if err := sinklib.SetLogDestination(&logged); err != nil {
		panic(err)
	}
	if err := sinklib.SetClinicianUI(&shown); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func fetch(t *testing.T, appointment, encounter string) Snapshot {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fhir/Appointment":
			fmt.Fprintf(w, `{"resourceType":"Bundle","entry":[{"resource":%s}]}`, appointment)
		case "/fhir/Encounter":
			fmt.Fprintf(w, `{"resourceType":"Bundle","entry":[{"resource":%s}]}`, encounter)
		default:
			fmt.Fprint(w, `{"resourceType":"Bundle"}`)
		}
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL+"/fhir", "", true)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func patient(id string) phi.Sensitive[string] { return phi.New("Patient/"+id, "", nil) }

// Only patient participants keep their actor; DecodeJSON seals subjects too.
func TestDecodeSealsPatientReferences(t *testing.T) {
	s := fetch(t,
		`{"resourceType":"Appointment","id":"a1","status":"booked","basedOn":[{"reference":"ServiceRequest/o1"}],
		  "participant":[{"actor":{"reference":"Practitioner/dr"}},{"actor":{"reference":"Patient/"}},{"actor":{"reference":"Patient/p1"}}]}`,
		`{"resourceType":"Encounter","id":"e1","status":"finished","subject":{"reference":"Patient/p1"},"appointment":[{"reference":"Appointment/a1"}]}`)
	a := s.Appointments[0]
	if len(a.Participant) != 3 || a.BasedOn[0].Reference != "ServiceRequest/o1" {
		t.Fatalf("appointment %s: %d participants", a.ID, len(a.Participant))
	}
	var zero phi.Sensitive[string]
	if !phi.Equal(a.Participant[0].Actor.Reference, zero) || !phi.Equal(a.Participant[1].Actor.Reference, zero) {
		t.Error("a practitioner or an empty patient reference was kept as the patient")
	}
	if !phi.Equal(a.Participant[2].Actor.Reference, patient("p1")) {
		t.Error("patient participant lost")
	}
	if !phi.Equal(s.Encounters[0].Subject.Reference, patient("p1")) {
		t.Error("encounter subject lost")
	}
}

// The tag on PatientRef is grant.Served: API responses and the clinician UI get
// the value, the log does not. (The database sink, also in Served, is not
// exercised here: this service has no database.)
func TestPatientTagIsServed(t *testing.T) {
	s := fetch(t, `{"resourceType":"Appointment","id":"a1","participant":[{"actor":{"reference":"Patient/p-tag"}}]}`,
		`{"resourceType":"Encounter","id":"e1"}`)
	ref := s.Appointments[0].Participant[0].Actor.Reference

	res := httptest.NewRecorder()
	withheld, err := sinklib.WriteJSONValue(res, http.StatusOK, sinklib.ValPHI(ref))
	if err != nil || len(withheld) != 0 || !strings.Contains(res.Body.String(), "Patient/p-tag") {
		t.Errorf("api response: withheld %v, err %v", withheld, err)
	}
	sinklib.Clinician("patient", ref)
	if !shown.has("Patient/p-tag") {
		t.Error("clinician UI did not receive the reference")
	}
	sinklib.Log("transition", sinklib.PHI("patient", ref))
	if logged.has("p-tag") || len(logged.lines) == 0 {
		t.Errorf("log: %v", logged.lines)
	}
}

func TestPseudonymOfNeedsAKey(t *testing.T) {
	if _, err := PseudonymOf("Appointment/a1"); err != phi.ErrNoPseudonymKey {
		t.Fatalf("err = %v", err)
	}
}
