package worker

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"example.com/labsync/internal/fakefhir"
	"example.com/labsync/internal/fhirlabs"
	"example.com/labsync/internal/notify"
	"example.com/labsync/internal/store"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// capture collects every log line of the test binary.
type capture struct {
	mu    sync.Mutex
	lines []string
}

func (c *capture) WriteLog(line string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lines = append(c.lines, line)
	return nil
}

func (c *capture) all() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Join(c.lines, "\n")
}

var logs = &capture{}

func TestMain(m *testing.M) {
	if err := phi.SetPseudonymKey([]byte("labsync-test-key-0123456789abcdef")); err != nil {
		panic(err)
	}
	if err := sinklib.SetLogDestination(logs); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

// Synthetic people. Every string here is a "secret" that must never reach a log line.
var (
	alice = fakefhir.Patient{ID: "pt-1001", MRN: "MRN7731905", Family: "Quillfeather", Given: "Odalys", BirthDate: "1961-04-09"}
	bruno = fakefhir.Patient{ID: "pt-1002", MRN: "MRN5520417", Family: "Vantongeren", Given: "Bruno", BirthDate: "1979-11-23"}
)

func secrets() []string {
	return []string{alice.ID, alice.MRN, alice.Family, alice.Given, alice.BirthDate,
		bruno.ID, bruno.MRN, bruno.Family, bruno.Given, bruno.BirthDate, "6.4", "6.9", "4.2", "141"}
}

type rig struct {
	fhir *fakefhir.Server
	w    *Worker
	rec  *notify.Recorder
	st   *store.Store
}

func newRig(t *testing.T) *rig {
	t.Helper()
	srv := fakefhir.New()
	t.Cleanup(srv.Close)
	srv.AddPatient(alice)
	srv.AddPatient(bruno)
	raw, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "labsync.db"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	rec := &notify.Recorder{}
	w := &Worker{
		FHIR:     &fhirlabs.Client{Base: srv.URL, HTTP: srv.Client(), Backoff: time.Millisecond, Ranges: fhirlabs.DefaultRanges},
		Store:    st,
		Notifier: rec,
	}
	return &rig{srv, w, rec, st}
}

func noSecrets(t *testing.T, where, text string) {
	t.Helper()
	for _, s := range secrets() {
		if strings.Contains(text, s) {
			t.Errorf("%s contains synthetic PHI %q:\n%s", where, s, text)
		}
	}
}

func TestSyncStoresAndAlerts(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-1", PatientID: alice.ID, LOINC: "2823-3", Status: "final", Value: "6.4", Unit: "mmol/L"})
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-2", PatientID: alice.ID, LOINC: "2951-2", Status: "final", Value: "141", Unit: "mmol/L"})
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-3", PatientID: bruno.ID, LOINC: "2823-3", Status: "final", Value: "4.2", Unit: "mmol/L"})

	st, err := r.w.SyncOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st != (Stats{Seen: 3, Changed: 3, Patients: 2, Alerts: 1}) {
		t.Fatalf("stats = %+v", st)
	}
	alerts := r.rec.Alerts()
	if len(alerts) != 1 || alerts[0].Observation != "obs-1" || alerts[0].Band != string(fhirlabs.BandCriticalHigh) {
		t.Fatalf("alerts = %+v", alerts)
	}
	if len(alerts[0].Patient) != 32 {
		t.Fatalf("alert patient is not a pseudonym: %q", alerts[0].Patient)
	}
	noSecrets(t, "alert", alerts[0].Text())

	// Nothing changed: no writes, no alerts.
	st, err = r.w.SyncOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Changed != 0 || st.Alerts != 0 {
		t.Fatalf("second sync = %+v", st)
	}

	// A corrected value is detected through the read-back and alerts again.
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-1", PatientID: alice.ID, LOINC: "2823-3", Status: "corrected", Value: "6.9", Unit: "mmol/L"})
	r.w.since = time.Time{} // the fake ignores _lastUpdated; resync everything
	st, err = r.w.SyncOnce(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Changed != 1 || st.Alerts != 1 {
		t.Fatalf("after correction = %+v", st)
	}
	noSecrets(t, "logs", logs.all())
}

func TestRetriesTransientErrors(t *testing.T) {
	r := newRig(t)
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-9", PatientID: bruno.ID, LOINC: "2823-3", Status: "final", Value: "4.2", Unit: "mmol/L"})
	r.fhir.Fail(2, 503, `{"resourceType":"OperationOutcome","issue":[{"diagnostics":"overloaded"}]}`)
	st, err := r.w.SyncOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Seen != 1 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestUpstreamErrorBodyIsNotQuoted(t *testing.T) {
	r := newRig(t)
	body := `{"resourceType":"OperationOutcome","issue":[{"diagnostics":"Patient Quillfeather, Odalys MRN7731905 locked"}]}`
	r.fhir.Fail(10, 500, body)
	_, err := r.w.SyncOnce(context.Background())
	if err == nil {
		t.Fatal("want an error")
	}
	noSecrets(t, "error", err.Error())
}

func TestUnknownPatientIsSkippedWithoutLeak(t *testing.T) {
	r := newRig(t)
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-7", PatientID: "pt-404", LOINC: "2823-3", Status: "final", Value: "6.4", Unit: "mmol/L"})
	st, err := r.w.SyncOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Failed != 1 {
		t.Fatalf("stats = %+v", st)
	}
	if strings.Contains(logs.all(), "pt-404") {
		t.Fatal("log holds the raw patient id")
	}
}

func TestRealisticPatientResource(t *testing.T) {
	r := newRig(t)
	r.fhir.RealisticPatients(true)
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-5", PatientID: alice.ID, LOINC: "2823-3", Status: "final", Value: "6.4", Unit: "mmol/L"})
	st, err := r.w.SyncOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st.Failed != 0 || st.Patients != 1 {
		t.Fatalf("stats = %+v; a Patient with meta/gender/text must be accepted", st)
	}
}

func TestResultWithoutValue(t *testing.T) {
	r := newRig(t)
	r.fhir.PutObs(fakefhir.Obs{ID: "obs-6", PatientID: bruno.ID, LOINC: "2823-3", Status: "cancelled"})
	for i := range 2 {
		st, err := r.w.SyncOnce(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if st.Failed != 0 || st.Changed != 1-i {
			t.Fatalf("sync %d: stats = %+v", i, st)
		}
	}
}
