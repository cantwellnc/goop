// Package fakefhir is an in-memory FHIR server for tests. All data is synthetic.
package fakefhir

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
)

// Patient is a synthetic patient.
type Patient struct {
	ID, MRN, Family, Given, BirthDate string
}

// Obs is a synthetic lab observation.
type Obs struct {
	ID, PatientID, LOINC, Status, Value, Unit string
	Version                                   int
}

// Server is a fake FHIR server.
type Server struct {
	*httptest.Server

	mu         sync.Mutex
	patients   map[string]Patient
	obs        []Obs
	pageSize   int
	failNext   int
	failStatus int
	failBody   string
	requests   int
	extra      bool
}

// New starts a server.
func New() *Server {
	s := &Server{patients: map[string]Patient{}, pageSize: 2}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	return s
}

// AddPatient adds or replaces a patient.
func (s *Server) AddPatient(p Patient) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.patients[p.ID] = p
}

// RealisticPatients makes Patient resources carry keys real servers send
// (meta, gender, active, text narrative).
func (s *Server) RealisticPatients(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.extra = on
}

// PutObs adds or replaces an observation (by id), bumping its version.
func (s *Server) PutObs(o Obs) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.obs {
		if s.obs[i].ID == o.ID {
			o.Version = s.obs[i].Version + 1
			s.obs[i] = o
			return
		}
	}
	o.Version = 1
	s.obs = append(s.obs, o)
}

// Fail makes the next n requests answer status with body.
func (s *Server) Fail(n, status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failNext, s.failStatus, s.failBody = n, status, body
}

// Requests returns how many requests were served.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	w.Header().Set("Content-Type", "application/fhir+json")
	if s.failNext > 0 {
		s.failNext--
		w.WriteHeader(s.failStatus)
		_, _ = w.Write([]byte(s.failBody))
		return
	}
	switch {
	case strings.HasPrefix(r.URL.Path, "/Patient/"):
		p, ok := s.patients[strings.TrimPrefix(r.URL.Path, "/Patient/")]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"resourceType":"OperationOutcome","issue":[{"diagnostics":"no Patient ` + r.URL.Path + `"}]}`))
			return
		}
		_ = json.NewEncoder(w).Encode(s.patientJSON(p))
	case r.URL.Path == "/Observation":
		page, _ := strconv.Atoi(r.URL.Query().Get("_page"))
		_ = json.NewEncoder(w).Encode(s.bundle(page))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (s *Server) patientJSON(p Patient) map[string]any {
	m := map[string]any{
		"resourceType": "Patient",
		"id":           p.ID,
		"identifier": []any{map[string]any{
			"type":  map[string]any{"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}}},
			"value": p.MRN,
		}},
		"name":      []any{map[string]any{"family": p.Family, "given": []any{p.Given}}},
		"birthDate": p.BirthDate,
	}
	if s.extra {
		m["meta"] = map[string]any{"versionId": "3", "lastUpdated": "2026-12-01T09:00:00Z"}
		m["gender"] = "female"
		m["active"] = true
		m["text"] = map[string]any{"status": "generated", "div": "<div>" + p.Given + " " + p.Family + "</div>"}
	}
	return m
}

func (s *Server) bundle(page int) map[string]any {
	lo := min(page*s.pageSize, len(s.obs))
	hi := min(lo+s.pageSize, len(s.obs))
	entries := []any{}
	for _, o := range s.obs[lo:hi] {
		p := s.patients[o.PatientID]
		entries = append(entries, map[string]any{"resource": map[string]any{
			"resourceType": "Observation",
			"id":           o.ID,
			"meta":         map[string]any{"versionId": strconv.Itoa(o.Version)},
			"status":       o.Status,
			"category":     []any{map[string]any{"coding": []any{map[string]any{"code": "laboratory"}}}},
			"code":         map[string]any{"coding": []any{map[string]any{"system": "http://loinc.org", "code": o.LOINC}}},
			"subject":      map[string]any{"reference": "Patient/" + o.PatientID, "display": p.Given + " " + p.Family},
			"issued":       "2026-12-30T10:00:00Z",
		}})
		if o.Value != "" {
			entries[len(entries)-1].(map[string]any)["resource"].(map[string]any)["valueQuantity"] = map[string]any{"value": json.Number(o.Value), "unit": o.Unit}
		}
	}
	b := map[string]any{"resourceType": "Bundle", "type": "searchset", "entry": entries}
	if hi < len(s.obs) {
		b["link"] = []any{map[string]any{"relation": "next", "url": s.URL + "/Observation?category=laboratory&_page=" + strconv.Itoa(page+1)}}
	}
	return b
}
