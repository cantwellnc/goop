package fhir

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequiresHTTPS(t *testing.T) {
	if _, err := NewClient("http://fhir.example/fhir", "", false); err == nil {
		t.Fatal("plain http accepted")
	}
}

func TestFetchFollowsPagesAndSkipsOutcomes(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/fhir/Appointment" && r.URL.Query().Get("page") == "":
			fmt.Fprintf(w, `{"resourceType":"Bundle","link":[{"relation":"next","url":"%s/fhir/Appointment?page=2"}],
				"entry":[{"resource":{"resourceType":"Appointment","id":"a1"}},{"resource":{"resourceType":"OperationOutcome"}}]}`, srv.URL)
		case r.URL.Path == "/fhir/Appointment":
			fmt.Fprint(w, `{"resourceType":"Bundle","entry":[{"resource":{"resourceType":"Appointment","id":"a2"}}]}`)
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
	if len(s.Appointments) != 2 {
		t.Fatalf("got %d appointments, want 2", len(s.Appointments))
	}
}

func TestErrorsCarryNoBodyOrURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no access to Patient/jane-doe", http.StatusForbidden)
	}))
	c, err := NewClient(srv.URL+"/fhir", "", true)
	if err != nil {
		t.Fatal(err)
	}
	_, statusErr := c.Fetch(context.Background())
	srv.Close()
	_, dialErr := c.Fetch(context.Background())

	for _, err := range []error{statusErr, dialErr} {
		if err == nil {
			t.Fatal("expected an error")
		}
		if msg := err.Error(); strings.Contains(msg, "jane") || strings.Contains(msg, "_elements") {
			t.Errorf("error leaks request or response content: %s", msg)
		}
	}
}

func TestRefusesCrossOriginNextLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"resourceType":"Bundle","link":[{"relation":"next","url":"http://evil.example/steal"}]}`)
	}))
	defer srv.Close()
	c, err := NewClient(srv.URL, "secret", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(context.Background()); err == nil {
		t.Fatal("followed a cross-origin link")
	}
}
