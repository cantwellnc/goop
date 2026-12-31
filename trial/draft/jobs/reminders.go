// Package jobs holds the follow-up reminder background job, first draft.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/cantwellnc/goop/trial/draft/repo"
	"github.com/cantwellnc/goop/trial/patient"
)

// Notifier sends a reminder. Production uses an SMS gateway; tests use a fake.
type Notifier interface {
	Remind(ctx context.Context, p patient.Patient) error
}

type ReminderError struct {
	Patient patient.Patient
	Err     error
}

func (e *ReminderError) Error() string { return "reminder for " + e.Patient.ID + ": " + e.Err.Error() }
func (e *ReminderError) Unwrap() error { return e.Err }

type Reminders struct {
	Repo   repo.Repository
	Notify Notifier
	Wards  []string
	sent   sync.Map
}

func (j *Reminders) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := j.Once(ctx); err != nil {
				slog.Error("reminder run failed", "err", err)
			}
		}
	}
}

func (j *Reminders) Once(ctx context.Context) error {
	var errs []error
	for _, w := range j.Wards {
		ps, err := j.Repo.ByWard(ctx, w)
		if err != nil {
			return fmt.Errorf("ward %s: %w", w, err)
		}
		due := slices.DeleteFunc(ps, func(p patient.Patient) bool {
			_, done := j.sent.Load(p.ID)
			return done
		})
		work := make(chan patient.Patient, len(due))
		for _, p := range due {
			work <- p
		}
		close(work)
		for p := range work {
			log.Printf("reminding %v", p.Phone)
			if err := j.Notify.Remind(ctx, p); err != nil {
				errs = append(errs, &ReminderError{p, err})
				continue
			}
			j.sent.Store(p.ID, p)
		}
	}
	return errors.Join(errs...)
}
