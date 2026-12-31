// Package notify sends abnormal-result alerts.
//
// goop has no notification sink (no SMS, pager, queue or e-mail sink in sinklib, and
// no phi.Sink for it), so an Alert carries no PHI at all: a pseudonymous patient
// token, the observation id, the test code and the band. The person paged opens the
// patient's chart in the clinical UI to see who it is and what the value was. This
// is a "pull" notification, and it is the only honest design without a reviewed
// notification sink. See TRIAL.md, gap G1.
package notify

import (
	"context"
	"sync"

	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Alert is a PHI-free notification. Every field is plain and must stay so: a
// Notifier is an interface, and passing a Sensitive to an interface method is
// PHI001.
type Alert struct {
	Patient     string // phi.Pseudonym token, never a name, MRN or FHIR id
	Observation string // FHIR Observation id
	LOINC       string
	Band        string // fhirlabs.Band
}

// Notifier delivers alerts. Implementations may forward an Alert anywhere: it
// holds nothing that needs a policy.
type Notifier interface {
	Notify(ctx context.Context, a Alert) error
}

// Text is the message body a transport sends.
func (a Alert) Text() string {
	return "labsync: " + a.Band + " result " + a.LOINC + " for patient " + a.Patient +
		" (observation " + a.Observation + "); open the chart for details"
}

// LogNotifier writes alerts to the log. It stands in for a pager or SMS gateway.
type LogNotifier struct{}

func (LogNotifier) Notify(_ context.Context, a Alert) error {
	sinklib.Log("alert", sinklib.Str("patient", a.Patient), sinklib.Str("observation", a.Observation),
		sinklib.Str("loinc", a.LOINC), sinklib.Str("band", a.Band))
	return nil
}

// Recorder keeps alerts in memory, for tests.
type Recorder struct {
	mu     sync.Mutex
	alerts []Alert
}

func (r *Recorder) Notify(_ context.Context, a Alert) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.alerts = append(r.alerts, a)
	return nil
}

// Alerts returns a copy of what was sent.
func (r *Recorder) Alerts() []Alert {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Alert(nil), r.alerts...)
}
