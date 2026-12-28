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
	if s.Appointments, err = search[Appointment](ctx, c, "Appointment", "status,start,basedOn,participant"); err != nil {
		return Snapshot{}, err
	}
	if s.Encounters, err = search[Encounter](ctx, c, "Encounter", "status,subject,appointment"); err != nil {
		return Snapshot{}, err
	}
	if s.ServiceRequests, err = search[ServiceRequest](ctx, c, "ServiceRequest", "status,intent,category,subject,encounter"); err != nil {
		return Snapshot{}, err
	}
	if s.DiagnosticReports, err = search[DiagnosticReport](ctx, c, "DiagnosticReport", "status,code,subject,basedOn"); err != nil {
		return Snapshot{}, err
	}
	if s.Procedures, err = search[Procedure](ctx, c, "Procedure", "status,subject,basedOn"); err != nil {
		return Snapshot{}, err
	}
	return s, nil
}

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

func search[T any](ctx context.Context, c *Client, resourceType, elements string) ([]T, error) {
	first := *c.base
	first.Path += "/" + resourceType
	first.RawQuery = url.Values{"_count": {pageSize}, "_elements": {elements}}.Encode()

	var out []T
	next := first.String()
	for page := 0; next != ""; page++ {
		if page == maxPages {
			return nil, fmt.Errorf("fhir: %s search exceeded %d pages", resourceType, maxPages)
		}
		b, err := c.get(ctx, next)
		if err != nil {
			return nil, fmt.Errorf("fhir: %s search: %w", resourceType, err)
		}
		for _, e := range b.Entry {
			// Search bundles may also carry OperationOutcome entries.
			var kind struct {
				ResourceType string `json:"resourceType"`
			}
			if err := json.Unmarshal(e.Resource, &kind); err != nil {
				return nil, fmt.Errorf("fhir: %s search: malformed entry", resourceType)
			}
			if kind.ResourceType != resourceType {
				continue
			}
			var r T
			if err := json.Unmarshal(e.Resource, &r); err != nil {
				return nil, fmt.Errorf("fhir: %s search: malformed resource", resourceType)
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
