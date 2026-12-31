// Package fhir is a minimal read-only FHIR R4 search client. Its errors never
// include URLs or response bodies, either of which can carry PHI.
package fhir

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cantwellnc/goop/trusted/phi"
)

const (
	pageSize     = "200"
	maxPages     = 500
	maxPageBytes = 16 << 20
)

// Client searches a FHIR server.
type Client struct {
	base  *url.URL
	token string
	http  *http.Client
}

// NewClient returns a client for baseURL. Plain HTTP is refused unless
// allowInsecure is set, which is only appropriate for local development.
func NewClient(baseURL, token string, allowInsecure bool) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Host == "" {
		return nil, errors.New("fhir: invalid base URL")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && allowInsecure) {
		return nil, errors.New("fhir: base URL must be https")
	}
	return &Client{base: u, token: token, http: &http.Client{
		Timeout: 30 * time.Second,
		// A redirect could send PHI requests and credentials elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}, nil
}

// Fetch reads every resource the journey logic needs. It returns an error
// rather than a partial snapshot, which could show a journey as complete only
// because its open orders were missing.
func (c *Client) Fetch(ctx context.Context) (Snapshot, error) {
	var s Snapshot
	var err error
	if s.Appointments, err = search(ctx, c, "Appointment", "status,start,basedOn,participant", patientActors); err != nil {
		return Snapshot{}, err
	}
	if s.Encounters, err = search[Encounter](ctx, c, "Encounter", "status,subject,appointment", nil); err != nil {
		return Snapshot{}, err
	}
	if s.ServiceRequests, err = search[ServiceRequest](ctx, c, "ServiceRequest", "status,intent,category,subject,encounter", nil); err != nil {
		return Snapshot{}, err
	}
	if s.DiagnosticReports, err = search[DiagnosticReport](ctx, c, "DiagnosticReport", "status,code,subject,basedOn", nil); err != nil {
		return Snapshot{}, err
	}
	if s.Procedures, err = search[Procedure](ctx, c, "Procedure", "status,subject,basedOn", nil); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

// SearchError is a failed search. Resource is one of the resource types Fetch
// names (a constant), Problem is constant text, and Err comes from get, whose
// errors never quote a URL or a body. Its text is checked by
// TestErrorsCarryNoBodyOrURL, not by phicheck (PHI009 trusts error types
// declared in ingestion packages).
type SearchError struct {
	Resource string
	Problem  string
	Err      error
}

func (e *SearchError) Error() string {
	msg := "fhir: " + e.Resource + " search"
	if e.Problem != "" {
		msg += ": " + e.Problem
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *SearchError) Unwrap() error { return e.Err }

type bundle struct {
	ResourceType string `json:"resourceType"`
	Link         []struct {
		Relation string `json:"relation"`
		URL      string `json:"url"`
	} `json:"link"`
	Entry []struct {
		Resource json.RawMessage `json:"resource"`
	} `json:"entry"`
}

// search decodes each resource with phi.DecodeJSON, which seals its patient
// references. fix, if set, then sees the resource and its JSON.
func search[T any](ctx context.Context, c *Client, resourceType, elements string, fix func(*T, json.RawMessage)) ([]T, error) {
	first := *c.base
	first.Path += "/" + resourceType
	first.RawQuery = url.Values{"_count": {pageSize}, "_elements": {elements}}.Encode()

	var out []T
	next := first.String()
	for page := 0; next != ""; page++ {
		if page == maxPages {
			return nil, &SearchError{Resource: resourceType, Problem: "exceeded the page limit"}
		}
		b, err := c.get(ctx, next)
		if err != nil {
			return nil, &SearchError{Resource: resourceType, Err: err}
		}
		for _, e := range b.Entry {
			// Search bundles may also carry OperationOutcome entries.
			var kind struct {
				ResourceType string `json:"resourceType"`
			}
			if err := json.Unmarshal(e.Resource, &kind); err != nil {
				return nil, &SearchError{Resource: resourceType, Problem: "malformed entry"}
			}
			if kind.ResourceType != resourceType {
				continue
			}
			var r T
			if err := phi.DecodeJSON(e.Resource, &r); err != nil {
				return nil, &SearchError{Resource: resourceType, Problem: "malformed resource"}
			}
			if fix != nil {
				fix(&r, e.Resource)
			}
			out = append(out, r)
		}
		next = ""
		for _, l := range b.Link {
			if l.Relation == "next" {
				next = l.URL
			}
		}
	}
	return out, nil
}

// patientActors keeps the actor of each participant that is a patient and zeroes
// the rest (practitioners, locations), which DecodeJSON sealed alike: once
// sealed, a reference's type cannot be read. If the participants cannot be
// matched up, none is kept, so the appointment has no patient and is skipped.
func patientActors(a *Appointment, raw json.RawMessage) {
	var plain struct {
		Participant []struct {
			Actor struct {
				Reference string `json:"reference"`
			} `json:"actor"`
		} `json:"participant"`
	}
	if json.Unmarshal(raw, &plain) != nil || len(plain.Participant) != len(a.Participant) {
		a.Participant = nil
		return
	}
	for i, p := range plain.Participant {
		if id, ok := strings.CutPrefix(p.Actor.Reference, "Patient/"); !ok || id == "" {
			a.Participant[i].Actor = PatientRef{}
		}
	}
}

func (c *Client) get(ctx context.Context, target string) (*bundle, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != c.base.Scheme || u.Host != c.base.Host {
		return nil, errors.New("refusing link to a different origin")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("could not build request")
	}
	req.Header.Set("Accept", "application/fhir+json")
	// HAPI otherwise reuses search results for a while, hiding updates.
	req.Header.Set("Cache-Control", "no-cache")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		// *url.Error embeds the URL; keep only the cause.
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, fmt.Errorf("request failed: %w", ue.Err)
		}
		return nil, errors.New("request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d", res.StatusCode)
	}
	var b bundle
	if err := json.NewDecoder(io.LimitReader(res.Body, maxPageBytes)).Decode(&b); err != nil || b.ResourceType != "Bundle" {
		return nil, errors.New("response is not a readable Bundle")
	}
	return &b, nil
}
