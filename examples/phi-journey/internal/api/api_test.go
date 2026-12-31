package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cantwellnc/goop/examples/phi-journey/internal/audit"
	"github.com/cantwellnc/goop/examples/phi-journey/internal/journey"
	"github.com/cantwellnc/goop/trusted/phi"
)

const token = "test-token-0123456789"

func TestMain(m *testing.M) {
	if err := phi.SetPseudonymKey([]byte("test-key-0123456789abcdef0123456789")); err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

type broken struct{}

func (broken) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func call(t *testing.T, auditTo io.Writer, path, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	tr := journey.NewTracker()
	tr.Update([]journey.Journey{{ID: "a1", Patient: phi.New("Patient/jane-doe", "", phi.AllowOnly(phi.SinkAPIResponse)), Stage: journey.Scheduled, Appointments: []string{"a1"}}}, time.Now())
	h, err := (&Server{Tracker: tr, Audit: audit.New(auditTo),
		StaleAfter: time.Minute}).Handler(token)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func TestAuthRequired(t *testing.T) {
	for _, bearer := range []string{"", "wrong"} {
		for _, path := range []string{"/journeys", "/journeys/a1"} {
			res := call(t, io.Discard, path, bearer)
			if res.Code != http.StatusUnauthorized || strings.Contains(res.Body.String(), "jane") {
				t.Errorf("%s bearer=%q: %d %s", path, bearer, res.Code, res.Body)
			}
		}
	}
}

func TestReadIsAuditedWithoutIdentifiers(t *testing.T) {
	var log bytes.Buffer
	res := call(t, &log, "/journeys/a1", token)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Patient/jane-doe") {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if !strings.Contains(log.String(), `"journey.read"`) || strings.Contains(log.String(), "jane") {
		t.Errorf("audit = %s", log.String())
	}
}

func TestAuditFailureWithholdsData(t *testing.T) {
	res := call(t, broken{}, "/journeys", token)
	if res.Code != http.StatusInternalServerError || strings.Contains(res.Body.String(), "jane") {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
}

// GET /journeys keeps the original API's shape: a top-level array, plain
// appointment IDs, history without an empty "from".
func TestListShape(t *testing.T) {
	res := call(t, io.Discard, "/journeys", token)
	body := res.Body.String()
	for _, want := range []string{`[{"id":"a1","patient":"Patient/jane-doe","stage":"scheduled"`, `"appointments":["a1"],"actions":[]`, `"history":[{"to":"scheduled","observed_at":"`} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %s: %s", want, body)
		}
	}
	if strings.Contains(body, `"from"`) {
		t.Errorf("empty from written: %s", body)
	}
}
