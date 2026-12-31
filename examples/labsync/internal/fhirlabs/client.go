// Package fhirlabs is labsync's ingestion adapter for a FHIR server: it fetches
// Patient and Observation resources and seals PHI at the boundary. It is listed in
// phicheck.json, so it may mint Sensitive values and is held to PHI009: nothing it
// returns or logs may quote input (URLs, bodies, decoder errors).
package fhirlabs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cantwellnc/goop/ingest/fhir"
	"github.com/cantwellnc/goop/ingest/grant"
)

// Client talks to one FHIR server.
type Client struct {
	Base       string // e.g. https://fhir.example.org/r4, no trailing slash
	HTTP       *http.Client
	MaxRetries int           // attempts after the first; zero means 3
	Backoff    time.Duration // first retry delay, doubled each time; zero means 200ms
	MaxBytes   int64         // per response; zero means 1 MiB
	Grant      grant.Grant   // grant every PHI field is sealed under; zero means grant.Stored
	Ranges     Ranges        // reference ranges used to classify results
}

// Error is every error this package returns. It never carries input text: no
// URL, no body, no decoder message.
type Error struct {
	Op       string // "patient", "search", "decode"
	Status   int    // HTTP status, or 0
	Attempts int
	Reason   string // one of the Reason* constants
	Field    string // for ReasonDecode: a constant path such as "status"; never input text
	Entry    int    // for ReasonDecode: bundle entry index, or -1
	kind     error  // preserved sentinel (context errors) or a *fhir.Error, for errors.Is/As
}

func decodeErr(field string, entry int) *Error {
	return &Error{Op: "decode", Reason: ReasonDecode, Field: field, Entry: entry}
}

const (
	ReasonTransport = "transport"
	ReasonStatus    = "status"
	ReasonDecode    = "decode"
	ReasonTooLarge  = "too-large"
	ReasonGaveUp    = "gave-up"
)

func (e *Error) Error() string {
	s := fmt.Sprintf("fhirlabs: %s: %s", e.Op, e.Reason)
	if e.Field != "" {
		s += " at " + e.Field
	}
	if e.Entry >= 0 && e.Reason == ReasonDecode {
		s += fmt.Sprintf(" in entry %d", e.Entry)
	}
	if e.Status != 0 {
		s += fmt.Sprintf(" (status %d)", e.Status)
	}
	if e.Attempts > 1 {
		s += fmt.Sprintf(" after %d attempts", e.Attempts)
	}
	return s
}

func (e *Error) Unwrap() error { return e.kind }

func (c *Client) grant() grant.Grant {
	if c.Grant == 0 {
		return grant.Stored
	}
	return c.Grant
}

func (c *Client) maxBytes() int64 {
	if c.MaxBytes <= 0 {
		return 1 << 20
	}
	return c.MaxBytes
}

// retryable reports whether a status is worth another attempt.
func retryable(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway ||
		code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

// get fetches one URL with retries and backoff and returns the body.
func (c *Client) get(ctx context.Context, op, u string) ([]byte, error) {
	retries := c.MaxRetries
	if retries <= 0 {
		retries = 3
	}
	delay := c.Backoff
	if delay <= 0 {
		delay = 200 * time.Millisecond
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	var last *Error
	for attempt := 1; attempt <= retries+1; attempt++ {
		if attempt > 1 {
			select {
			case <-ctx.Done():
				return nil, &Error{Op: op, Reason: ReasonGaveUp, Attempts: attempt - 1, kind: ctx.Err()}
			case <-time.After(delay):
			}
			delay *= 2
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, &Error{Op: op, Reason: ReasonTransport, Attempts: attempt}
		}
		req.Header.Set("Accept", "application/fhir+json")
		res, err := hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, &Error{Op: op, Reason: ReasonGaveUp, Attempts: attempt, kind: ctx.Err()}
			}
			last = &Error{Op: op, Reason: ReasonTransport, Attempts: attempt}
			continue
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, c.maxBytes()+1))
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			last = &Error{Op: op, Reason: ReasonStatus, Status: res.StatusCode, Attempts: attempt}
			if retryable(res.StatusCode) {
				continue
			}
			return nil, last
		}
		if err != nil {
			last = &Error{Op: op, Reason: ReasonTransport, Attempts: attempt}
			continue
		}
		if int64(len(body)) > c.maxBytes() {
			return nil, &Error{Op: op, Reason: ReasonTooLarge, Attempts: attempt}
		}
		return body, nil
	}
	last.Reason = ReasonGaveUp
	return nil, last
}

// Patient fetches Patient/{id} and decodes it with goop's ingest/fhir under the
// client's grant.
func (c *Client) Patient(ctx context.Context, id string) (fhir.Patient, error) {
	body, err := c.get(ctx, "patient", c.Base+"/Patient/"+url.PathEscape(id))
	if err != nil {
		return fhir.Patient{}, err
	}
	body, ok := projectPatient(body)
	if !ok {
		return fhir.Patient{}, decodeErr("patient", -1)
	}
	p, err := fhir.Read(bytes.NewReader(body), fhir.Options{Grant: c.grant()})
	if err != nil {
		// fhir.Read returns only *fhir.Error (a reason, a constant path, an offset),
		// kept for errors.As; Error() does not print it.
		return fhir.Patient{}, &Error{Op: "patient", Reason: ReasonDecode, Field: "patient", Entry: -1, kind: err}
	}
	return p, nil
}

// Observations returns laboratory Observations updated since the given time,
// following the bundle's next links.
func (c *Client) Observations(ctx context.Context, since time.Time) ([]Observation, error) {
	q := url.Values{}
	q.Set("category", "laboratory")
	q.Set("_sort", "_lastUpdated")
	if !since.IsZero() {
		q.Set("_lastUpdated", "gt"+since.UTC().Format(time.RFC3339))
	}
	next := c.Base + "/Observation?" + q.Encode()
	var out []Observation
	for page := 0; next != ""; page++ {
		if page >= 100 {
			return nil, errors.New("fhirlabs: too many pages")
		}
		body, err := c.get(ctx, "search", next)
		if err != nil {
			return nil, err
		}
		obs, link, err := c.decodeBundle(body)
		if err != nil {
			return nil, err
		}
		out = append(out, obs...)
		next = link
		if next != "" && !strings.HasPrefix(next, c.Base+"/") {
			return nil, errors.New("fhirlabs: next link leaves the server")
		}
	}
	return out, nil
}

// patientKeys are the top-level keys goop's ingest/fhir reads. It rejects any other
// key, and real servers send meta, text (a narrative that repeats the name), gender,
// active and extensions, so the adapter drops those before decoding. Nested
// unknown keys (name[].period, identifier[].assigner, ...) still fail the read:
// see TRIAL.md, gap G3.
var patientKeys = map[string]bool{
	"resourceType": true, "id": true, "name": true, "identifier": true,
	"birthDate": true, "telecom": true, "address": true,
}

func projectPatient(body []byte) ([]byte, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return nil, false
	}
	for k := range m {
		if !patientKeys[k] {
			delete(m, k)
		}
	}
	out, err := json.Marshal(m)
	return out, err == nil
}
