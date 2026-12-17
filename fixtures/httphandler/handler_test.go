package httphandler

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandlers(t *testing.T) {
	rec := httptest.NewRecorder()
	PatientJSON(rec, httptest.NewRequest("GET", "/p", nil))
	want := `{"ward":"4W","name":"Jane Synthetic","chart_name":"Jane Synthetic","age":41}`
	// fake.Name admits only the clinician UI, so "chart_name" must be the default.
	want = strings.Replace(want, `"chart_name":"Jane Synthetic"`, `"chart_name":"[withheld]"`, 1)
	if rec.Body.String() != want {
		t.Errorf("got %s", rec.Body)
	}
	rec = httptest.NewRecorder()
	PatientHTML(rec, httptest.NewRequest("GET", "/p", nil))
	if !strings.Contains(rec.Body.String(), "<strong>Name:</strong> Jane Synthetic") {
		t.Errorf("got %s", rec.Body)
	}
}
