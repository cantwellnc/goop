package fhirlabs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/cantwellnc/goop/ingest/fhir"
)

const secret = "Quillfeather"

func TestDecodeErrorsNeverQuoteInput(t *testing.T) {
	obs := func(over string) string {
		base := map[string]string{
			"resourceType": `"Observation"`, "id": `"o1"`, "status": `"final"`,
			"subject": `{"reference":"Patient/p1"}`, "valueQuantity": `{"value":6.1,"unit":"mmol/L"}`,
		}
		k, v, _ := strings.Cut(over, "=")
		base[k] = v
		var parts []string
		for k, v := range base {
			parts = append(parts, `"`+k+`":`+v)
		}
		return `{"resourceType":"Bundle","entry":[{"resource":{` + strings.Join(parts, ",") + `}}]}`
	}
	cases := []string{
		`{"resourceType":"` + secret + `"}`,
		`{"resourceType":"Bundle","entry":[` + secret,
		obs(`resourceType="` + secret + `"`),
		obs(`id="` + secret + ` Odalys"`),
		obs(`status="` + secret + `"`),
		obs(`subject={"reference":"` + secret + `"}`),
		obs(`subject={"reference":"Patient/` + secret + ` Odalys"}`),
		obs(`valueQuantity={"value":"` + secret + `"}`),
		obs(`valueQuantity={"value":1e999}`),
		obs(`valueQuantity={"value":6.1,"unit":"` + secret + ` Odalys"}`),
	}
	c := &Client{Ranges: DefaultRanges}
	for i, body := range cases {
		_, _, err := c.decodeBundle([]byte(body))
		if err == nil {
			t.Errorf("case %d: want an error", i)
			continue
		}
		if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "1e999") {
			t.Errorf("case %d: error quotes input: %v", i, err)
		}
		var fe *Error
		if !errors.As(err, &fe) || fe.Reason != ReasonDecode {
			t.Errorf("case %d: not a decode *Error: %v", i, err)
		}
	}
}

func TestClassify(t *testing.T) {
	k := DefaultRanges["2823-3"]
	for v, want := range map[float64]Band{2.0: BandCriticalLow, 3.0: BandLow, 4.2: BandNormal, 5.5: BandHigh, 6.4: BandCriticalHigh} {
		if got := k.classify(v); got != want {
			t.Errorf("classify(%v) = %s, want %s", v, got, want)
		}
	}
}

func TestRetryThenGiveUp(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte(`{"issue":[{"diagnostics":"` + secret + ` ` + r.URL.String() + `"}]}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL, HTTP: srv.Client(), Backoff: time.Millisecond, MaxRetries: 2}
	_, err := c.Observations(context.Background(), time.Now())
	var fe *Error
	if !errors.As(err, &fe) || fe.Reason != ReasonGaveUp || fe.Status != 503 || fe.Attempts != 3 || n != 3 {
		t.Fatalf("err = %v, attempts %d", err, n)
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "laboratory") {
		t.Fatalf("error quotes the body or URL: %v", err)
	}
}

func TestCancelDuringBackoff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	c := &Client{Base: srv.URL, HTTP: srv.Client(), Backoff: time.Hour}
	_, err := c.Observations(ctx, time.Time{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestPatientDecodeErrorKeepsFHIRReason(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"resourceType":"Patient","id":"p1","name":[{"family":"` + secret + `","period":{}}]}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL, HTTP: srv.Client()}
	_, err := c.Patient(context.Background(), "p1")
	var fe *fhir.Error
	if !errors.As(err, &fe) || fe.Reason != fhir.ReasonUnknown {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("error quotes input: %v", err)
	}
}
