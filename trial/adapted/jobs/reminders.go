// Package jobs is the follow-up reminder job after making phicheck pass.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	trialingest "github.com/cantwellnc/goop/trial/ingest/trial"
	"github.com/cantwellnc/goop/trial/adapted/repo"
	"github.com/cantwellnc/goop/trusted/sinklib"
)

// Notifier sends a reminder. It takes the unwrapped record: an SMS gateway
// needs the real phone number.
type Notifier interface {
	Remind(ctx context.Context, r trialingest.Record) error
}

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
		recs, err := j.Repo.ByWard(ctx, w)
		if err != nil {
			return fmt.Errorf("ward %s: %w", w, err)
		}
		for _, r := range recs {
			if _, done := j.sent.Load(r.ID); done {
				continue
			}
			p := trialingest.Wrap(r)
			sinklib.Log("reminding", sinklib.Str("id", p.ID), sinklib.PHI("phone", p.Phone))
			if err := j.Notify.Remind(ctx, r); err != nil {
				errs = append(errs, fmt.Errorf("remind %s: %w", r.ID, err))
				continue
			}
			j.sent.Store(r.ID, true)
		}
	}
	return errors.Join(errs...)
}
