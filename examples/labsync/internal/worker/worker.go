// Package worker is labsync's sync loop: poll FHIR for lab Observations, keep
// patients and results in the database, and alert on abnormal results that are new
// or changed.
package worker

import (
	"context"
	"errors"
	"strconv"
	"time"

	"example.com/labsync/internal/fhirlabs"
	"example.com/labsync/internal/notify"
	"example.com/labsync/internal/store"
	"github.com/cantwellnc/goop/trusted/phi"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Worker syncs one FHIR server into one database.
type Worker struct {
	FHIR     *fhirlabs.Client
	Store    *store.Store
	Notifier notify.Notifier
	Interval time.Duration // between polls; zero means one minute
	Now      func() time.Time

	since time.Time
}

// Stats counts what one sync did.
type Stats struct {
	Seen, Changed, Patients, Alerts, Failed int
}

// token is the only form of a patient identity that goes to the log or an alert.
func token(s phi.Sensitive[string]) string {
	t, err := phi.Pseudonym(s)
	if err != nil {
		return "unkeyed"
	}
	return t
}

// alerting reports whether a band pages someone.
func alerting(b fhirlabs.Band) bool {
	return b == fhirlabs.BandCriticalHigh || b == fhirlabs.BandCriticalLow || b == fhirlabs.BandHigh
}

// SyncOnce runs one poll.
func (w *Worker) SyncOnce(ctx context.Context) (Stats, error) {
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	started := now()
	obs, err := w.FHIR.Observations(ctx, w.since)
	if err != nil {
		return Stats{}, err
	}
	var st Stats
	for _, o := range obs {
		st.Seen++
		if err := w.one(ctx, o, &st); err != nil {
			st.Failed++
			sinklib.Log("result failed", sinklib.Str("patient", token(o.Subject)),
				sinklib.Str("observation", o.ID), sinklib.Str("error", err.Error()))
		}
	}
	if st.Failed == 0 {
		w.since = started
	}
	return st, nil
}

func (w *Worker) one(ctx context.Context, o fhirlabs.Observation, st *Stats) error {
	known, err := w.Store.HasPatient(ctx, o.PatientID)
	if err != nil {
		return err
	}
	if !known {
		p, err := w.FHIR.Patient(ctx, o.PatientID)
		if err != nil {
			return err
		}
		if err := w.Store.PutPatient(ctx, p); err != nil {
			return err
		}
		st.Patients++
	}
	prev, err := w.Store.Result(ctx, o.ID)
	isNew := errors.Is(err, store.ErrNotFound)
	if err != nil && !isNew {
		return err
	}
	changed := isNew || prev.Status != o.Status || prev.Band != o.Band || !phi.Equal(prev.Value, o.Value)
	if !changed {
		return nil
	}
	if err := w.Store.PutResult(ctx, o); err != nil {
		return err
	}
	st.Changed++
	sinklib.Log("result stored", sinklib.Str("patient", token(o.Subject)), sinklib.Str("observation", o.ID),
		sinklib.Str("loinc", o.LOINC), sinklib.Str("band", string(o.Band)), sinklib.Str("new", strconv.FormatBool(isNew)))
	if alerting(o.Band) && o.Status != "entered-in-error" && o.Status != "cancelled" {
		a := notify.Alert{Patient: token(o.Subject), Observation: o.ID, LOINC: o.LOINC, Band: string(o.Band)}
		if err := w.Notifier.Notify(ctx, a); err != nil {
			return err
		}
		st.Alerts++
	}
	return nil
}

// Run polls until ctx is done. A failed poll is retried with exponential backoff,
// capped at ten intervals.
func (w *Worker) Run(ctx context.Context) error {
	interval := w.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	wait := time.Duration(0)
	failures := 0
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
		st, err := w.SyncOnce(ctx)
		if err != nil {
			failures++
			wait = min(interval<<failures, 10*interval)
			sinklib.Log("sync failed", sinklib.Str("error", err.Error()), sinklib.Str("retry_in", wait.String()))
			continue
		}
		failures = 0
		wait = interval
		sinklib.Log("sync done", sinklib.Str("seen", strconv.Itoa(st.Seen)), sinklib.Str("changed", strconv.Itoa(st.Changed)),
			sinklib.Str("patients", strconv.Itoa(st.Patients)), sinklib.Str("alerts", strconv.Itoa(st.Alerts)),
			sinklib.Str("failed", strconv.Itoa(st.Failed)))
	}
}
